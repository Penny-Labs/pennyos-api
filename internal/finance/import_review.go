package finance

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Version zero also covers clients that created a preview before review
// editing existed. Never apply or discard someone else's newer edits.
func (s *scope) checkReview(job importJob) error {
	version, err := pageNumber(s.query, "version", 0)
	if err != nil {
		return err
	}
	if version != job.ReviewVersion {
		return conflict
	}
	return nil
}

func discardImport(s *scope, r *http.Request) (any, error) {
	job, _, err := s.loadImport(chi.URLParam(r, "importId"))
	if err != nil {
		return nil, err
	}
	if job.Status == "applied" {
		return nil, &problem{http.StatusConflict, "import_applied"}
	}
	if err := s.checkReview(job); err != nil {
		return nil, err
	}
	tag, err := s.tx.Exec(s.ctx, "DELETE FROM pennyos.imports WHERE workspace_id=$1::uuid AND id=$2::uuid AND status <> 'applied'", s.workspace, job.ID)
	if err == nil && tag.RowsAffected() != 1 {
		return nil, conflict
	}
	return map[string]string{"id": job.ID}, err
}

// Keep a saved decision immutable after apply. Link to the current record
// separately, including for old inline jobs and duplicate-only reimports.
func (s *scope) attachActivity(job importJob) error {
	index := make(map[string]int)
	ids := []string{}
	for i, row := range job.Rows {
		if job.Status == "applied" || row.Preserved || row.Action == "duplicate" {
			index[row.Entry.ExternalID] = i
			ids = append(ids, row.Entry.ExternalID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.tx.Query(s.ctx, `SELECT t.external_id,t.id::text,r.data,t.rule_result,t.correction,t.split_plan,coalesce(t.details->>'amount','')
		FROM pennyos.activity t JOIN pennyos.account_sources s
		  ON (s.workspace_id,s.account_id,s.id)=(t.workspace_id,t.account_id,t.source_id)
		JOIN pennyos.activity_revisions r
		  ON (r.workspace_id,r.entry_id,r.revision)=(t.workspace_id,t.id,t.revision)
		WHERE t.workspace_id=$1::uuid AND t.account_id=$2::uuid AND t.source_id=$3::uuid
		  AND t.removed_at IS NULL AND 'activity'=ANY(s.fields) AND t.external_id=ANY($4)`, s.workspace, job.AccountID, job.SourceID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var externalID, id, amount string
		var split *splitPlan
		var entry entryData
		var correction *classification
		var rule *ruleResult
		if err := rows.Scan(&externalID, &id, &entry, &rule, &correction, &split, &amount); err != nil {
			return err
		}
		row := &job.Rows[index[externalID]]
		current := entry.classified(rule, correction)
		row.Current = &current
		if split != nil {
			if job.Status == "preview" && row.Action == "update" {
				entry = row.Entry
			}
			if amount != "" {
				entry.Amount = amount
			}
			entry.classification = entry.classified(rule, correction)
			split.review(entry)
			row.Split = split
		}
		if job.Status == "applied" {
			row.TransactionID = id
		}
	}
	return rows.Err()
}

func (row importRow) editable() bool {
	return !row.Preserved && (row.Action == "insert" || row.Action == "update")
}

// Filter by the classification shown to the user. Applied rows and existing
// records use the current transaction when its source is still selected.
// Only positions are materialized for the count. Fetch one page of full
// decisions and retain the absolute positions for subsequent edits.
func (s *scope) filteredRows(job *importJob, filter string, offset, limit int) error {
	if filter != "duplicates" && filter != "unclassified" && filter != "uncategorized" {
		return invalid("invalid_selection")
	}
	const query = `WITH decisions AS (
		SELECT position,decision FROM pennyos.import_rows WHERE workspace_id=$1::uuid AND import_id=$2::uuid
		UNION ALL
		SELECT ordinality-1,value FROM jsonb_array_elements($3::jsonb) WITH ORDINALITY
	), classified AS (
		SELECT d.position,d.decision->>'action' AS action,
			CASE WHEN t.id IS NULL THEN d.decision->'correction' ELSE t.correction END AS correction,
			CASE WHEN t.id IS NULL THEN d.decision->'rule' ELSE t.rule_result END AS rule,
			COALESCE(r.data,d.decision->'entry') AS entry,t.split_plan IS NOT NULL AS split
		FROM decisions d
		LEFT JOIN pennyos.activity t ON t.workspace_id=$1::uuid AND t.account_id=$4::uuid AND t.source_id=$5::uuid
			AND t.removed_at IS NULL AND t.external_id=d.decision->'entry'->>'externalId'
			AND ($6 OR d.decision->>'preserved'='true' OR d.decision->>'action'='duplicate')
			AND EXISTS (SELECT FROM pennyos.account_sources a WHERE a.workspace_id=$1::uuid
			    AND a.account_id=$4::uuid AND a.id=$5::uuid AND 'activity'=ANY(a.fields))
		LEFT JOIN pennyos.activity_revisions r ON (r.workspace_id,r.entry_id,r.revision)=(t.workspace_id,t.id,t.revision)
	), matches AS (
		SELECT position FROM classified WHERE CASE $7::text
			WHEN 'duplicates' THEN action='duplicate'
			WHEN 'unclassified' THEN COALESCE(correction->>'kind',NULLIF(rule->>'kind',''),entry->>'kind')='unclassified'
			WHEN 'uncategorized' THEN NOT split AND COALESCE(correction->>'category',NULLIF(rule->>'category',''),entry->>'category')=''
		END
	)
	SELECT count(*),ARRAY(SELECT position FROM matches ORDER BY position OFFSET $8 LIMIT $9) FROM matches`
	var positions []int64
	err := s.tx.QueryRow(s.ctx, query, s.workspace, job.ID, job.inline, job.AccountID, job.SourceID,
		job.Status == "applied", filter, offset, limit).Scan(&job.FilteredTotal, &positions)
	if err != nil || len(positions) == 0 {
		return err
	}
	if job.inline != nil {
		for _, position := range positions {
			job.Rows = append(job.Rows, job.inline[position])
		}
	} else {
		rows, err := s.tx.Query(s.ctx, `SELECT decision FROM pennyos.import_rows
			WHERE workspace_id=$1::uuid AND import_id=$2::uuid AND position=ANY($3) ORDER BY position`, s.workspace, job.ID, positions)
		if err != nil {
			return err
		}
		job.Rows, err = pgx.CollectRows(rows, pgx.RowTo[importRow])
		if err != nil {
			return err
		}
	}
	for i, position := range positions {
		p := int(position)
		job.Rows[i].Position = &p
	}
	return nil
}

func editPreview(s *scope, r *http.Request) (any, error) {
	job, a, err := s.loadImport(chi.URLParam(r, "importId"))
	if err != nil {
		return nil, err
	}
	if job.Status != "preview" || a.authority("activity") != job.SourceID {
		return nil, conflict
	}
	if err := s.checkReview(job); err != nil {
		return nil, err
	}
	input, err := read[struct {
		Position   int             `json:"position"`
		Line       int             `json:"line"`
		Correction *classification `json:"correction"`
		Reset      bool            `json:"reset"`
	}](r)
	if err != nil || input.Position < 0 || input.Position >= job.Counts.Total || input.Reset == (input.Correction != nil) {
		return nil, invalid("invalid_request")
	}
	rows, err := s.readRows(job, input.Position, 1, false)
	if err != nil {
		return nil, err
	}
	row := &rows[0]
	if row.Line != input.Line || !row.editable() {
		return nil, conflict
	}
	if c := input.Correction; c != nil && (c.normalize() != "" || row.Entry.Basis != nil && c.Kind != "sale") {
		return nil, invalid("invalid_classification")
	}
	row.Correction = input.Correction
	if input.Reset {
		row.Rule = nil
	}
	if err := s.writeDecisions(job, input.Position, rows); err != nil {
		return nil, err
	}
	if err := s.finishReview(&job); err != nil {
		return nil, err
	}
	return s.importPage(job, false)
}

func (s *scope) writeDecisions(job importJob, start int, rows []importRow) error {
	if job.inline != nil {
		copy(job.inline[start:], rows)
		return nil
	}
	tag, err := s.tx.Exec(s.ctx, `UPDATE pennyos.import_rows d SET decision=v.value
		FROM jsonb_array_elements($4::jsonb) WITH ORDINALITY v
		WHERE d.workspace_id=$1::uuid AND d.import_id=$2::uuid
		  AND d.position=$3::bigint+v.ordinality-1`, s.workspace, job.ID, start, rows)
	if err == nil && tag.RowsAffected() != int64(len(rows)) {
		return errIncompletePreview
	}
	return err
}

func (s *scope) finishReview(job *importJob) error {
	return s.tx.QueryRow(s.ctx, `UPDATE pennyos.imports SET review_version=review_version+1,
	    rows=COALESCE($3::jsonb,rows)
	    WHERE workspace_id=$1::uuid AND id=$2::uuid AND status='preview' RETURNING review_version`,
		s.workspace, job.ID, job.inline).Scan(&job.ReviewVersion)
}
