package finance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

type ruleExample struct {
	Date        string         `json:"date"`
	Description string         `json:"description"`
	Amount      string         `json:"amount"`
	Before      classification `json:"before"`
	After       classification `json:"after"`
	BeforeTags  []string       `json:"beforeTags,omitempty"`
	AfterTags   []string       `json:"afterTags,omitempty"`
	ManualTags  bool           `json:"manualTags,omitempty"`
}

type ruleReview struct {
	Matched   int           `json:"matched"`
	Changes   int           `json:"changes"`
	Protected int           `json:"protected"`
	Examples  []ruleExample `json:"examples"`
	Token     string        `json:"token"`
	rule      transactionRule
	digest    *json.Encoder
	apply     bool
}

// A test is read-only. On confirmation replay the same scope under the
// workspace lock. A changed set of matching records rolls back both the
// rule save and all its effects. Only a small example set leaves the API.
func (s *scope) reviewRule(a *account, rule transactionRule, importID, token string) (ruleReview, error) {
	h := sha256.New()
	review := ruleReview{rule: rule, apply: token != "", digest: json.NewEncoder(h), Examples: []ruleExample{}}
	src := a.authority("activity")
	var job importJob
	if importID != "" {
		var err error
		job, _, err = s.loadImport(importID)
		if err != nil {
			return review, err
		}
		if job.AccountID != a.ID || job.SourceID != src {
			return review, missing
		}
		if job.Status != "preview" && job.Status != "applied" {
			return review, invalid("invalid_preview")
		}
	}
	// Only strings, integers and booleans are encoded into the hash.
	_ = review.digest.Encode([]any{s.workspace, a.ID, src, rule.Definition, job.ID, job.Status, job.ReviewVersion})
	var err error
	if job.Status == "preview" {
		err = s.reviewDraft(job, &review)
	} else {
		err = s.reviewActivity(a.ID, src, importID, &review)
	}
	if err != nil {
		return review, err
	}
	review.Token = hex.EncodeToString(h.Sum(nil))
	if review.apply && (review.Token != token || review.Changes == 0) {
		return review, &problem{409, "rule_review_changed"}
	}
	return review, nil
}

func (r *ruleReview) consider(id string, e entryData, source string, prev *ruleResult, protected, manualTags bool) *ruleResult {
	if !r.rule.Definition.matches(e, source) {
		return nil
	}
	r.Matched++
	_ = r.digest.Encode([]any{id, e, prev, protected, manualTags})
	next := r.rule.result()
	if protected || r.rule.Definition.conflicts(e) || manualTags && next.Kind == "" && next.Category == "" {
		r.Protected++
		return nil
	}
	// A test applies just the requested actions. A tag-only change must
	// never erase an earlier rule's classification, or vice versa.
	var tags []string
	if manualTags {
		next.Tags = nil
	}
	if prev != nil {
		tags = prev.Tags
		if (next.Kind == "" && prev.Kind != "") || (next.Category == "" && prev.Category != "") || (len(next.Tags) == 0 && len(tags) > 0) {
			for _, credit := range append([]ruleCredit{{prev.ID, prev.Name}}, prev.Additional...) {
				if credit.ID != next.ID {
					next.Additional = append(next.Additional, credit)
				}
			}
		}
		if next.Kind == "" {
			next.Kind = prev.Kind
		}
		if next.Category == "" {
			next.Category = prev.Category
		}
		if len(next.Tags) == 0 {
			next.Tags = tags
		}
	}
	before, after := e.classified(prev, nil), e.classified(next, nil)
	if before == after && (manualTags || slices.Equal(tags, next.Tags)) {
		return nil
	}
	r.Changes++
	if len(r.Examples) < 5 {
		r.Examples = append(r.Examples, ruleExample{e.Date, e.Description, e.Amount, before, after, tags, next.Tags, manualTags})
	}
	if !r.apply {
		return nil
	}
	return next
}

func (s *scope) reviewDraft(job importJob, review *ruleReview) error {
	for start := 0; start < job.Counts.Total; start += importBatchSize {
		rows, err := s.readRows(job, start, importBatchSize, false)
		if err != nil {
			return err
		}
		changed := false
		for i := range rows {
			row := &rows[i]
			if next := review.consider(row.Entry.ExternalID, row.Entry, "import", row.Rule, !row.editable() || row.Correction != nil, row.ManualTags); next != nil {
				row.Rule = next
				changed = true
			}
		}
		if changed {
			if err := s.writeDecisions(job, start, rows); err != nil {
				return err
			}
		}
	}
	if review.apply {
		return s.finishReview(&job)
	}
	return nil
}

// A transaction-scoped cursor lets review and application share a bounded
// scan without loading the account history into memory or skipping rows.
func (s *scope) reviewActivity(accountID, sourceID, importID string, review *ruleReview) error {
	_, err := s.tx.Exec(s.ctx, `DECLARE rule_entries NO SCROLL CURSOR FOR
		SELECT t.id::text,r.data,t.correction IS NOT NULL OR t.split_plan IS NOT NULL,t.rule_result,r.import_id IS NOT NULL,t.details ? 'tags'
		FROM pennyos.activity t JOIN pennyos.activity_revisions r
		  ON (t.workspace_id,t.id,t.revision)=(r.workspace_id,r.entry_id,r.revision)
		WHERE t.workspace_id=$1::uuid AND t.account_id=$2::uuid AND t.source_id=$3::uuid
		  AND t.removed_at IS NULL AND ($4='' OR r.import_id::text=$4)
		ORDER BY t.id`, s.workspace, accountID, sourceID, importID)
	if err != nil {
		return err
	}
	fetch := fmt.Sprintf("FETCH FORWARD %d FROM rule_entries", importBatchSize)
	for {
		rows, err := s.tx.Query(s.ctx, fetch)
		if err != nil {
			return err
		}
		updates, count, err := review.activityMatches(rows)
		if err != nil {
			return err
		}
		if len(updates) > 0 {
			tag, err := s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET rule_result=u.value FROM jsonb_each($1::jsonb) u
				WHERE workspace_id=$2::uuid AND account_id=$3::uuid AND source_id=$4::uuid
				AND id=u.key::uuid AND correction IS NULL`,
				updates, s.workspace, accountID, sourceID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(len(updates)) {
				return conflict
			}
		}
		if count < importBatchSize {
			return nil
		}
	}
}

func (r *ruleReview) activityMatches(rows pgx.Rows) (map[string]*ruleResult, int, error) {
	defer rows.Close()
	updates := map[string]*ruleResult{}
	count := 0
	for rows.Next() {
		var id string
		var e entryData
		var rule *ruleResult
		var imported, manualTags, protected bool
		if err := rows.Scan(&id, &e, &protected, &rule, &imported, &manualTags); err != nil {
			return nil, 0, err
		}
		source := "manual"
		if imported {
			source = "import"
		}
		if next := r.consider(id, e, source, rule, protected, manualTags); next != nil {
			updates[id] = next
		}
		count++
	}
	return updates, count, rows.Err()
}
