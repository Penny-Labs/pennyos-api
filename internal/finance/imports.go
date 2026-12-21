package finance

import (
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
)

const (
	csvHeader = "external_id,date,description,amount,currency,kind,category,reference,basis"
	maxRows   = 500
	maxCSV    = 512 * 1024
)

type importRow struct {
	Line      int       `json:"line"`
	Original  entryData `json:"original"`
	Entry     entryData `json:"entry"`
	Action    string    `json:"action"`
	Error     string    `json:"error,omitempty"`
	Preserved bool      `json:"preserved"`
	Previous  int       `json:"previousRevision"`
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
	ID        string      `json:"id"`
	AccountID string      `json:"accountId"`
	SourceID  string      `json:"sourceId"`
	CreatedAt time.Time   `json:"createdAt"`
	AppliedAt *time.Time  `json:"appliedAt"`
	Status    string      `json:"status"`
	Counts    counts      `json:"counts"`
	Rows      []importRow `json:"rows,omitempty"`
}

func invalidCSV(line int, message string) []importRow {
	return []importRow{{Line: line, Action: "error", Error: message}}
}

func parseCSV(data, currency, today string) []importRow {
	if len(data) > maxCSV {
		return invalidCSV(1, "Use a file of at most 512 KiB.")
	}
	if !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return invalidCSV(1, "Use a UTF-8 CSV without null characters.")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, strings.Split(csvHeader, ",")) {
		return invalidCSV(1, "Use exactly these columns in order: "+csvHeader)
	}
	rows := []importRow{}
	seen := map[string]bool{}
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parse *csv.ParseError
			line := len(rows) + 2
			if errors.As(err, &parse) {
				line = parse.Line
			}
			return append(rows, invalidCSV(line, "Check CSV quoting. Enclose descriptions containing commas in double quotes.")...)
		}
		line, _ := reader.FieldPos(0)
		if len(rows) >= maxRows {
			return invalidCSV(line, "Split the file into at most 500 data rows per import.")
		}
		if len(fields) != 9 {
			rows = append(rows, invalidCSV(line, "Expected 9 columns. Keep empty fields and the separating commas.")...)
			continue
		}
		raw := entryData{ExternalID: fields[0], Date: fields[1], Description: fields[2], Amount: fields[3], Currency: fields[4],
			classification: classification{Kind: fields[5], Category: fields[6], Reference: fields[7]}}
		if fields[8] != "" {
			raw.Basis = &fields[8]
		}
		row := importRow{Line: line, Original: raw, Entry: raw}
		row.Error = row.Entry.normalize(currency, today)
		if row.Error == "" && seen[row.Entry.ExternalID] {
			row.Error = "Use each external_id only once within a file."
		}
		if row.Error != "" {
			row.Action = "error"
		}
		seen[row.Entry.ExternalID] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return invalidCSV(2, "Add at least one transaction below the header.")
	}
	return rows
}

func countRows(rows []importRow) counts {
	c := counts{Total: len(rows)}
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
	return c
}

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
	existing, err := s.tx.Query(s.ctx, `SELECT t.external_id,t.revision,t.correction IS NOT NULL,r.data
        FROM pennyos.activity t JOIN pennyos.activity_revisions r ON r.workspace_id=t.workspace_id
            AND r.entry_id=t.id AND r.revision=t.revision
        WHERE t.workspace_id=$1::uuid AND t.account_id=$2::uuid AND t.source_id=$3::uuid AND t.external_id=ANY($4)`,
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
		if err := existing.Scan(&id, &version, &corrected, &data); err != nil {
			return err
		}
		row := &rows[index[id]]
		row.Previous = version
		row.Preserved = corrected
		row.Action = "update"
		if reflect.DeepEqual(row.Entry, data) {
			row.Action = "duplicate"
		}
	}
	return existing.Err()
}

func previewImport(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		SourceID string `json:"sourceId"`
		CSV      string `json:"csv"`
	}](r)
	if err != nil {
		return nil, err
	}
	if input.SourceID == "" || input.SourceID != a.authority("activity") {
		return nil, invalid("activity_source_required")
	}
	job := importJob{AccountID: a.ID, SourceID: input.SourceID, Status: "preview", Rows: parseCSV(input.CSV, a.Currency, s.today)}
	if err := s.plan(a.ID, job.SourceID, job.Rows); err != nil {
		return nil, err
	}
	job.Counts = countRows(job.Rows)
	if job.Counts.Failed > 0 {
		job.Status = "invalid"
	}
	err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.imports(workspace_id,account_id,source_id,status,counts,rows)
        VALUES ($1::uuid,$2::uuid,$3::uuid,$4,$5,$6) RETURNING id::text,created_at`,
		s.workspace, a.ID, job.SourceID, job.Status, job.Counts, job.Rows).Scan(&job.ID, &job.CreatedAt)
	return job, err
}

func recentImports(s *scope, _ *http.Request) (any, error) {
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	rows, err := s.tx.Query(s.ctx, `SELECT id::text,account_id::text,source_id::text,created_at,applied_at,status,counts
        FROM pennyos.imports WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
        ORDER BY created_at DESC,id DESC LIMIT 50`, s.workspace, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []importJob{}
	for rows.Next() {
		var job importJob
		if err := rows.Scan(&job.ID, &job.AccountID, &job.SourceID, &job.CreatedAt, &job.AppliedAt, &job.Status, &job.Counts); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *scope) loadImport(id string) (importJob, *account, error) {
	var job importJob
	err := s.tx.QueryRow(s.ctx, `SELECT id::text,account_id::text,source_id::text,created_at,applied_at,status,counts,rows
        FROM pennyos.imports WHERE workspace_id=$1::uuid AND id::text=$2`, s.workspace, id).
		Scan(&job.ID, &job.AccountID, &job.SourceID, &job.CreatedAt, &job.AppliedAt, &job.Status, &job.Counts, &job.Rows)
	if err != nil {
		return job, nil, err
	}
	a, err := s.account(job.AccountID)
	return job, a, err
}

func readImport(s *scope, r *http.Request) (any, error) {
	job, _, err := s.loadImport(chi.URLParam(r, "importId"))
	return job, err
}

func applyImport(s *scope, r *http.Request) (any, error) {
	job, a, err := s.loadImport(chi.URLParam(r, "importId"))
	if err != nil {
		return nil, err
	}
	switch job.Status {
	case "applied", "stale":
		return job, nil
	case "invalid":
		return nil, invalid("invalid_preview")
	}

	// A new revision or changed field authority invalidates the old preview.
	// All rows and the applied marker commit together. If the connection is
	// lost, reading this job distinguishes a committed apply from a retry.
	current := slices.Clone(job.Rows)
	if err = s.plan(a.ID, job.SourceID, current); err != nil {
		return nil, err
	}
	if job.SourceID != a.authority("activity") || !reflect.DeepEqual(current, job.Rows) {
		job.Status = "stale"
		_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.imports SET status='stale' WHERE workspace_id=$1::uuid AND id=$2::uuid`, s.workspace, job.ID)
		return job, err
	}
	if err = s.persistRows(a, job.SourceID, job.ID, job.Rows); err != nil {
		return nil, err
	}
	job.Status = "applied"
	job.Counts.Processed = job.Counts.Total
	err = s.tx.QueryRow(s.ctx, `UPDATE pennyos.imports SET status='applied',applied_at=clock_timestamp(),counts=$1
        WHERE workspace_id=$2::uuid AND id=$3::uuid RETURNING applied_at`, job.Counts, s.workspace, job.ID).Scan(&job.AppliedAt)
	return job, err
}
