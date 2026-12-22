package finance

import (
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
)

type importRow struct {
	Position  *int        `json:"position,omitempty"`
	Line      int         `json:"line"`
	Original  sourceEntry `json:"original"`
	Entry     entryData   `json:"entry"`
	Action    string      `json:"action"`
	Error     string      `json:"error,omitempty"`
	Preserved bool        `json:"preserved"`
	ruleOverrides
	Previous      int             `json:"previousRevision"`
	Rule          *ruleResult     `json:"rule,omitempty"`
	Correction    *classification `json:"correction,omitempty"`
	TransactionID string          `json:"transactionId,omitempty"`
	Current       *classification `json:"current,omitempty"`
	Split         *splitPlan      `json:"split,omitempty"`
}

type counts struct {
	Total      int `json:"total"`
	Insert     int `json:"insert"`
	Update     int `json:"update"`
	Duplicates int `json:"duplicates"`
	Failed     int `json:"failed"`
	Preserved  int `json:"preserved"`
	Processed  int `json:"processed"`
}

type importJob struct {
	inline        []importRow
	ReviewVersion int         `json:"reviewVersion"`
	RowOffset     int         `json:"rowOffset,omitempty"`
	FilteredTotal *int        `json:"filteredTotal,omitempty"`
	ID            string      `json:"id"`
	AccountID     string      `json:"accountId"`
	SourceID      string      `json:"sourceId"`
	CreatedAt     time.Time   `json:"createdAt"`
	AppliedAt     *time.Time  `json:"appliedAt"`
	Status        string      `json:"status"`
	Counts        counts      `json:"counts"`
	Rows          []importRow `json:"rows,omitempty"`
}

func invalidCSV(line int, message string) []importRow {
	return []importRow{{Line: line, Action: "error", Error: message}}
}

func (c *counts) add(rows []importRow) {
	c.Total += len(rows)
	for _, row := range rows {
		switch row.Action {
		case "insert":
			c.Insert++
		case "update":
			c.Update++
		case "duplicate":
			c.Duplicates++
		case "error":
			c.Failed++
		}
		if row.Preserved {
			c.Preserved++
		}
	}
}

// Probe the unique source key and the revision key once per requested ID.
// An array predicate can instead read the entire account for every batch
// when a statement is replayed before PostgreSQL has fresh statistics.
const importMatches = `
    FROM unnest($4::text[]) AS wanted(external_id)
    CROSS JOIN LATERAL (
        SELECT id,external_id,revision,correction,split_plan,details,rule_result,removed_at
        FROM pennyos.activity
        WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND source_id=$3::uuid
          AND external_id=wanted.external_id
        LIMIT 1
    ) t
    CROSS JOIN LATERAL (
        SELECT data FROM pennyos.activity_revisions
        WHERE workspace_id=$1::uuid AND entry_id=t.id AND revision=t.revision
        LIMIT 1
    ) r`

func (s *scope) plan(accountID, src string, rows []importRow) error {
	index := map[string]int{}
	ids := []string{}
	for i := range rows {
		row := &rows[i]
		if row.Error != "" {
			continue
		}
		row.Action = "insert"
		row.Previous = 0
		row.Preserved = false
		index[row.Entry.ExternalID] = i
		ids = append(ids, row.Entry.ExternalID)
	}
	if len(ids) == 0 {
		return nil
	}
	existing, err := s.tx.Query(s.ctx, `SELECT t.external_id,t.revision,t.correction IS NOT NULL OR t.split_plan IS NOT NULL,r.data,
        t.details ? 'tags',t.details ? 'description',t.details ? 'ignored',t.removed_at IS NOT NULL`+importMatches,
		s.workspace, accountID, src, ids)
	if err != nil {
		return err
	}
	defer existing.Close()
	for existing.Next() {
		var id string
		var version int
		var corrected bool
		var data entryData
		var manual ruleOverrides
		var removed bool
		if err := existing.Scan(&id, &version, &corrected, &data, &manual.ManualTags, &manual.ManualName, &manual.ManualIgnore, &removed); err != nil {
			return err
		}
		row := &rows[index[id]]
		if removed {
			row.Action = "error"
			row.Error = "This ID belongs to a removed manual transaction. Restore it or use a different transaction ID."
			continue
		}
		row.Previous = version
		row.Preserved = corrected
		row.ruleOverrides = manual
		row.Action = "update"
		if reflect.DeepEqual(row.Entry, data) {
			row.Action = "duplicate"
		}
	}
	return existing.Err()
}

func readStatement(s *scope, r *http.Request) (*account, importInput, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, importInput{}, err
	}
	input, err := read[importInput](r)
	if err != nil {
		return nil, input, err
	}
	err = s.prepareStatement(a, &input)
	return a, input, err
}

func (s *scope) prepareStatement(a *account, input *importInput) error {
	if input.SourceID == "" || input.SourceID != a.authority("activity") {
		return invalid("activity_source_required")
	}
	if input.UploadID != "" {
		if input.CSV != "" {
			return invalid("invalid_request")
		}
		return s.openUpload(a, input)
	}
	return nil
}

func inspectImport(s *scope, r *http.Request) (any, error) {
	a, input, err := readStatement(s, r)
	if err != nil {
		return nil, err
	}
	offset, err := pageNumber(s.query, "issueOffset", 0)
	if err != nil {
		return nil, err
	}
	rules, err := s.rules([]string{a.ID})
	if err != nil {
		return nil, err
	}
	var summary csvInspection
	info, err := input.stream(a.Currency, s.today, func(rows []importRow) error {
		rules.suggest(rows, "import")
		summary.summarize(rows, offset)
		return nil
	})
	info.Total, info.Failed, info.Unclassified = summary.Total, summary.Failed, summary.Unclassified
	info.Samples, info.Issues = summary.Samples, summary.Issues
	info.ColumnKey = info.columnKey()
	return info, err
}

// An error near the end displaces a successful sample from an earlier batch.
// The total counts cover every record even when there are many diagnostics.
const issuePageSize = 100

func (c *csvInspection) summarize(rows []importRow, offset int) {
	c.Total += len(rows)
	const sampleSize = 5
	for _, row := range rows {
		if row.Error != "" {
			if c.Failed >= offset && len(c.Issues) < issuePageSize {
				c.Issues = append(c.Issues, csvIssue{Line: row.Line, Message: row.Error})
			}
			if c.Failed < sampleSize {
				c.Samples = slices.Insert(c.Samples, c.Failed, row)
				if len(c.Samples) > sampleSize {
					c.Samples = c.Samples[:sampleSize]
				}
			}
			c.Failed++
			continue
		}
		if row.Entry.classified(row.Rule, nil).Kind == "unclassified" {
			c.Unclassified++
		}
		if len(c.Samples) < sampleSize {
			c.Samples = append(c.Samples, row)
		}
	}
}

func previewImport(s *scope, r *http.Request) (any, error) {
	a, input, err := readStatement(s, r)
	if err != nil {
		return nil, err
	}
	// A storage marker prevents an older binary from interpreting a paged
	// preview as an empty inline array during a rolling upgrade.
	job := importJob{AccountID: a.ID, SourceID: input.SourceID, Status: "preview"}
	err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.imports(workspace_id,account_id,source_id,status,counts,rows)
		VALUES ($1::uuid,$2::uuid,$3::uuid,'preview','{}','{"storage":"paged"}') RETURNING id::text,created_at`,
		s.workspace, a.ID, job.SourceID).Scan(&job.ID, &job.CreatedAt)
	if err != nil {
		return nil, err
	}
	rules, err := s.rules([]string{a.ID})
	if err != nil {
		return nil, err
	}
	_, err = input.stream(a.Currency, s.today, func(batch []importRow) error { return s.appendRows(&job, batch, rules) })
	if err != nil {
		return nil, err
	}
	if job.Counts.Failed > 0 {
		job.Status = "invalid"
	}
	_, err = s.tx.Exec(s.ctx, "UPDATE pennyos.imports SET status=$1,counts=$2 WHERE workspace_id=$3::uuid AND id=$4::uuid", job.Status, job.Counts, s.workspace, job.ID)
	if err != nil {
		return nil, err
	}
	if input.UploadID != "" {
		if err := s.discardUpload(a.ID, input.UploadID); err != nil {
			return nil, err
		}
	}
	return s.importPage(job, false)
}

func recentImports(s *scope, _ *http.Request) (any, error) {
	offset, err := pageNumber(s.query, "offset", 0)
	if err != nil {
		return nil, err
	}
	limit, err := pageNumber(s.query, "limit", 50)
	if err != nil || limit < 1 || limit > 50 {
		return nil, invalid("invalid_selection")
	}
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	rows, err := s.tx.Query(s.ctx, `SELECT id::text,account_id::text,source_id::text,created_at,applied_at,status,counts,review_version
        FROM pennyos.imports WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
        ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4`, s.workspace, ids, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []importJob{}
	for rows.Next() {
		var job importJob
		if err := rows.Scan(&job.ID, &job.AccountID, &job.SourceID, &job.CreatedAt, &job.AppliedAt, &job.Status, &job.Counts, &job.ReviewVersion); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *scope) loadImport(id string) (importJob, *account, error) {
	var job importJob
	err := s.tx.QueryRow(s.ctx, `SELECT id::text,account_id::text,source_id::text,created_at,applied_at,status,counts,review_version,
        CASE WHEN jsonb_typeof(rows)='array' THEN rows END
        FROM pennyos.imports WHERE workspace_id=$1::uuid AND id::text=$2`, s.workspace, id).
		Scan(&job.ID, &job.AccountID, &job.SourceID, &job.CreatedAt, &job.AppliedAt, &job.Status, &job.Counts, &job.ReviewVersion, &job.inline)
	if err != nil {
		return job, nil, err
	}
	a, err := s.account(job.AccountID)
	return job, a, err
}

func readImport(s *scope, r *http.Request) (any, error) {
	job, _, err := s.loadImport(chi.URLParam(r, "importId"))
	if err != nil {
		return nil, err
	}
	return s.importPage(job, true)
}

func applyImport(s *scope, r *http.Request) (any, error) {
	job, a, err := s.loadImport(chi.URLParam(r, "importId"))
	if err != nil {
		return nil, err
	}
	switch job.Status {
	case "applied", "stale":
		return s.importPage(job, false)
	case "invalid":
		return nil, invalid("invalid_preview")
	}
	if err := s.checkReview(job); err != nil {
		return nil, err
	}

	applied, err := s.applyRows(job, a)
	if err != nil {
		return nil, err
	}
	if !applied {
		job.Status = "stale"
		_, err = s.tx.Exec(s.ctx, "UPDATE pennyos.imports SET status='stale' WHERE workspace_id=$1::uuid AND id=$2::uuid", s.workspace, job.ID)
	} else {
		job.Status = "applied"
		job.Counts.Processed = job.Counts.Total
		err = s.tx.QueryRow(s.ctx, `UPDATE pennyos.imports SET status='applied',applied_at=clock_timestamp(),counts=$1
        WHERE workspace_id=$2::uuid AND id=$3::uuid RETURNING applied_at`, job.Counts, s.workspace, job.ID).Scan(&job.AppliedAt)
	}
	if err != nil {
		return nil, err
	}
	return s.importPage(job, false)
}
