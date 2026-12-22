package finance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

// Rules and corrections can change independently of both the source revision
// and detail version. The key is a precondition, never an access credential.
func (e transaction) reviewKey() string {
	state, _ := json.Marshal([]any{e.ID, e.Revision, e.DetailVersion, e.Entry.classification, e.Corrected, e.Rule})
	sum := sha256.Sum256(state)
	return hex.EncodeToString(sum[:16])
}

type editTarget struct {
	ID        string `json:"id"`
	ReviewKey string `json:"reviewKey"`
}

type batchChanges struct {
	Kind          *string  `json:"kind"`
	Category      *string  `json:"category"`
	TagAction     string   `json:"tagAction"`
	Tags          []string `json:"tags"`
	Pending       *bool    `json:"pending"`
	Ignored       *bool    `json:"ignored"`
	TaxDeductible *bool    `json:"taxDeductible"`
	Reviewed      *bool    `json:"reviewed"`
}

func (b batchChanges) editsDetails() bool {
	return b.TagAction != "" || b.Pending != nil || b.Ignored != nil || b.TaxDeductible != nil || b.Reviewed != nil
}

func (b batchChanges) normalize() error {
	switch b.TagAction {
	case "":
		if b.Tags != nil || (b.Kind == nil && b.Category == nil && !b.editsDetails()) {
			return invalid("invalid_request")
		}
	case "add", "remove":
		if len(b.Tags) == 0 {
			return invalid("invalid_tag")
		}
	case "replace":
		if b.Tags == nil {
			return invalid("invalid_tag")
		}
	default:
		return invalid("invalid_request")
	}
	return normalizeTags(b.Tags)
}

func (b batchChanges) editedTags(e transaction) []string {
	if b.TagAction == "replace" {
		return b.Tags
	}
	current := e.Details.Tags
	if current == nil && e.Rule != nil {
		current = e.Rule.Tags
	}
	tags := make([]string, 0, len(current)+len(b.Tags))
	seen := map[string]bool{}
	if b.TagAction == "remove" {
		for _, name := range b.Tags {
			seen[strings.ToLower(name)] = true
		}
	}
	for _, name := range current {
		key := strings.ToLower(name)
		if !seen[key] {
			tags = append(tags, name)
			seen[key] = true
		}
	}
	if b.TagAction == "add" {
		for _, name := range b.Tags {
			if !seen[strings.ToLower(name)] {
				tags = append(tags, name)
			}
		}
	}
	return tags
}

type batchUpdate struct {
	Correction *classification     `json:"correction,omitempty"`
	Details    *transactionDetails `json:"details,omitempty"`
}

func (b batchChanges) apply(e transaction) (batchUpdate, error) {
	var change batchUpdate
	if b.Kind != nil || b.Category != nil {
		if e.Split != nil {
			return change, invalid("split_in_use")
		}
		c := e.Entry.classification
		if b.Kind != nil {
			c.Kind = *b.Kind
		}
		if b.Category != nil {
			c.Category = *b.Category
		}
		if c.normalize() != "" || e.Entry.Basis != nil && c.Kind != "sale" {
			return change, invalid("invalid_classification")
		}
		change.Correction = &c
	}
	if b.editsDetails() {
		d := e.Details
		if b.Reviewed != nil {
			d.Reviewed = *b.Reviewed
		}
		if b.Pending != nil {
			d.Pending = *b.Pending
		}
		if b.Ignored != nil {
			d.Ignored = b.Ignored
		}
		if b.TaxDeductible != nil {
			d.TaxDeductible = *b.TaxDeductible
		}
		if b.TagAction != "" {
			d.Tags = b.editedTags(e)
		}
		change.Details = &d
	}
	return change, nil
}

func editTransactions(s *scope, r *http.Request) (any, error) {
	input, err := read[struct {
		Entries []editTarget `json:"entries"`
		Changes batchChanges `json:"changes"`
	}](r)
	if err != nil || len(input.Entries) == 0 {
		return nil, invalid("invalid_request")
	}
	if err := input.Changes.normalize(); err != nil {
		return nil, err
	}
	selection, err := s.selectPeriod()
	if err != nil {
		return nil, err
	}
	// The workspace lock covers every chunk. Any stale, inaccessible or
	// incompatible entry rolls the entire request back, including earlier chunks.
	seen := make(map[string]string, len(input.Entries))
	for targets := range slices.Chunk(input.Entries, importBatchSize) {
		ids := make([]pgtype.UUID, len(targets))
		for i, target := range targets {
			if len(target.ReviewKey) != 32 || seen[target.ID] != "" || ids[i].Scan(target.ID) != nil || ids[i].String() != target.ID {
				return nil, invalid("invalid_request")
			}
			seen[target.ID] = target.ReviewKey
		}
		if err = s.updateBatch(selection.AccountIDs, ids, seen, input.Changes); err != nil {
			return nil, err
		}
	}
	return map[string]int{"updated": len(input.Entries)}, nil
}

func (s *scope) updateBatch(accounts []string, ids []pgtype.UUID, keys map[string]string, changes batchChanges) error {
	rows, err := s.tx.Query(s.ctx, currentActivity+" AND t.id=ANY($3::uuid[])", s.workspace, accounts, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	updates := make(map[string]batchUpdate, len(ids))
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return err
		}
		if e.ReviewKey != keys[e.ID] {
			return &problem{http.StatusConflict, "transaction_changed"}
		}
		if updates[e.ID], err = changes.apply(e); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(updates) != len(ids) {
		return missing
	}
	result, err := s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET
		correction=COALESCE(u.value->'correction', correction),
		rule_result=CASE WHEN NOT (u.value ? 'correction') OR rule_result ?| ARRAY['tags','rename','ignore'] THEN rule_result END,
		details=COALESCE(u.value->'details', details),
		detail_version=detail_version+(u.value ? 'details')::int
		FROM jsonb_each($1::jsonb) u WHERE workspace_id=$2::uuid AND id=u.key::uuid`, updates, s.workspace)
	if err != nil {
		return err
	}
	if result.RowsAffected() != int64(len(updates)) {
		return conflict
	}
	return nil
}
