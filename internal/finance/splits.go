package finance

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

type splitPart struct {
	Category string `json:"category"`
	Amount   string `json:"amount"`
	Notes    string `json:"notes,omitempty"`
	Ignored  bool   `json:"ignored,omitempty"`
}

// Keep the amount and classification the user allocated. A later source
// change can make the plan obsolete without making it safe to discard it.
type splitPlan struct {
	Kind        string      `json:"kind"`
	Amount      string      `json:"amount"`
	Parts       []splitPart `json:"parts"`
	NeedsReview bool        `json:"needsReview,omitempty"`
}

func (p *splitPlan) review(entry entryData) {
	p.NeedsReview = entry.Basis != nil || p.Kind != entry.Kind || p.Amount != entry.Amount
}

func (e transaction) canSplit() bool {
	if e.Entry.Basis != nil || e.Entry.Amount == "0.00" {
		return false
	}
	out := strings.HasPrefix(e.Entry.Amount, "-")
	switch e.Entry.Kind {
	case "expense":
		return out
	case "refund", "income", "interest", "dividend":
		return !out
	}
	return false
}

func (e transaction) allocate(parts []splitPart) (*splitPlan, error) {
	if parts == nil {
		return nil, invalid("invalid_request")
	}
	if len(parts) == 0 {
		return nil, nil
	}
	if !e.canSplit() || len(parts) < 2 {
		return nil, invalid("invalid_split")
	}
	total := decimal.Zero
	for i := range parts {
		p := &parts[i]
		p.Category = strings.TrimSpace(p.Category)
		p.Notes = strings.TrimSpace(strings.ReplaceAll(p.Notes, "\r\n", "\n"))
		if !validText(p.Category, 80) || normalizeCash(&p.Amount, false) != nil || p.Amount == "0.00" ||
			p.Notes != "" && !validText(strings.ReplaceAll(p.Notes, "\n", " "), 1000) {
			return nil, invalid("invalid_split")
		}
		total = total.Add(decimal.RequireFromString(p.Amount))
	}
	if !total.Equal(decimal.RequireFromString(e.Entry.Amount).Abs()) {
		return nil, invalid("split_total_mismatch")
	}
	return &splitPlan{Kind: e.Entry.Kind, Amount: e.Entry.Amount, Parts: parts}, nil
}

func editSplits(s *scope, r *http.Request) (any, error) {
	input, err := read[struct {
		ReviewKey string      `json:"reviewKey"`
		Parts     []splitPart `json:"parts"`
	}](r)
	if err != nil || input.ReviewKey == "" {
		return nil, invalid("invalid_request")
	}
	e, err := s.transaction(chi.URLParam(r, "entryId"))
	if err != nil {
		return nil, err
	}
	if input.ReviewKey != e.ReviewKey {
		return nil, &problem{http.StatusConflict, "transaction_changed"}
	}
	plan, err := e.allocate(input.Parts)
	if err != nil {
		return nil, err
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET split_plan=$1,detail_version=detail_version+1
		WHERE workspace_id=$2::uuid AND id=$3::uuid`, plan, s.workspace, e.ID)
	if err != nil {
		return nil, err
	}
	return s.transaction(e.ID)
}

// Category amounts are contributions, so a refund reduces spending. Parts
// sharing a category contribute to one transaction count for that category.
func (p *splitPlan) contributions() map[string]decimal.Decimal {
	out := map[string]decimal.Decimal{}
	for _, part := range p.Parts {
		if part.Ignored {
			continue
		}
		n := decimal.RequireFromString(part.Amount)
		if p.Kind == "refund" {
			n = n.Neg()
		}
		out[part.Category] = out[part.Category].Add(n)
	}
	return out
}

func (p *splitPlan) allIgnored() bool {
	if p == nil || p.NeedsReview {
		return false
	}
	for _, part := range p.Parts {
		if !part.Ignored {
			return false
		}
	}
	return true
}
