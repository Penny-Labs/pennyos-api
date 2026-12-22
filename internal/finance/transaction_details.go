package finance

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Omitted overrides follow the latest statement, including on reimport.
type editableFields struct {
	Description string `json:"description,omitempty"`
	Date        string `json:"date,omitempty"`
	Amount      string `json:"amount,omitempty"`
}

type transactionDetails struct {
	editableFields
	transactionAnnotations
}

type transactionAnnotations struct {
	Channel string `json:"channel,omitempty"`
	Notes   string `json:"notes,omitempty"`
	// An explicit empty list clears suggested tags. Omission follows the rule.
	Tags          []string `json:"tags,omitzero"`
	Pending       bool     `json:"pending,omitempty"`
	Ignored       *bool    `json:"ignored,omitempty"`
	TaxDeductible bool     `json:"taxDeductible,omitempty"`
	Reviewed      bool     `json:"reviewed,omitempty"`
}

// An explicit false means the user chose to count this transaction even
// when its rule would exclude it.
func (e transaction) ignored() bool {
	if e.Details.Ignored != nil {
		return *e.Details.Ignored
	}
	return e.Rule != nil && e.Rule.Ignore
}

func (e *transaction) applyDetails() {
	d := e.Details
	if d.Description == "" && e.Rule != nil {
		d.Description = e.Rule.Rename
	}
	if d.editableFields == (editableFields{}) {
		return
	}
	e.SourceValues = &editableFields{Description: e.Entry.Description, Date: e.Entry.Date, Amount: e.Entry.Amount}
	if d.Description != "" {
		e.Entry.Description = d.Description
	}
	if d.Date != "" {
		e.Entry.Date = d.Date
	}
	if d.Amount != "" {
		e.Entry.Amount = d.Amount
	}
}

func normalizeTags(tags []string) error {
	seen := make(map[string]bool)
	for i, name := range tags {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if !validText(name, 80) || strings.Contains(name, ",") || seen[key] {
			return invalid("invalid_tag")
		}
		seen[key], tags[i] = true, name
	}
	return nil
}

func (d *transactionAnnotations) normalize() error {
	d.Channel = strings.TrimSpace(d.Channel)
	d.Notes = strings.TrimSpace(strings.ReplaceAll(d.Notes, "\r\n", "\n"))
	if d.Channel != "" && !validText(d.Channel, 80) ||
		d.Notes != "" && !validText(strings.ReplaceAll(d.Notes, "\n", " "), 2000) {
		return invalid("invalid_transaction_details")
	}
	return normalizeTags(d.Tags)
}

func (d *transactionDetails) normalize(today string) error {
	d.Description = strings.TrimSpace(d.Description)
	if d.Description != "" && !validText(d.Description, 240) ||
		d.Date != "" && (!validDate(d.Date) || d.Date > today) {
		return invalid("invalid_transaction_details")
	}
	if d.Amount != "" {
		if err := normalizeCash(&d.Amount, true); err != nil {
			return err
		}
	}
	return d.transactionAnnotations.normalize()
}

func editTransactionDetails(s *scope, r *http.Request) (any, error) {
	input, err := read[struct {
		Revision      int                 `json:"revision"`
		DetailVersion *int                `json:"detailVersion"`
		Details       *transactionDetails `json:"details"`
	}](r)
	if err != nil || input.Details == nil || input.DetailVersion == nil || input.Revision < 1 {
		return nil, invalid("invalid_request")
	}
	if err := input.Details.normalize(s.today); err != nil {
		return nil, err
	}
	e, err := s.transaction(chi.URLParam(r, "entryId"))
	if err != nil {
		return nil, err
	}
	if e.Revision != input.Revision || e.DetailVersion != *input.DetailVersion {
		return nil, &problem{http.StatusConflict, "transaction_changed"}
	}
	if e.Split != nil && input.Details.Amount != e.Details.Amount {
		return nil, invalid("split_in_use")
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET details=$1, detail_version=detail_version+1
		WHERE workspace_id=$2::uuid AND id=$3::uuid`, input.Details, s.workspace, e.ID)
	if err != nil {
		return nil, err
	}
	return s.transaction(e.ID)
}
