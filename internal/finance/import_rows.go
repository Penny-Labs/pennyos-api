package finance

import (
	"errors"
	"net/url"
	"reflect"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Keep the original maximum response size for clients that don't request
// pages. This limits one response, never the number of transactions in a job.
const importPageSize = 500

func pageNumber(q url.Values, key string, fallback int) (int, error) {
	values, ok := q[key]
	if !ok {
		return fallback, nil
	}
	n, err := strconv.Atoi(values[0])
	if len(values) != 1 || err != nil || n < 0 {
		return 0, invalid("invalid_selection")
	}
	return n, nil
}

func (s *scope) importPage(job importJob, errorsFirst bool) (importJob, error) {
	offset, err := pageNumber(s.query, "offset", 0)
	if err != nil {
		return job, err
	}
	limit, err := pageNumber(s.query, "limit", importPageSize)
	if err != nil || limit < 1 || limit > importPageSize {
		return job, invalid("invalid_selection")
	}
	job.RowOffset = offset
	if filters, ok := s.query["filter"]; ok && (job.Status == "preview" || job.Status == "applied") {
		if len(filters) != 1 {
			return job, invalid("invalid_selection")
		}
		err = s.filteredRows(&job, filters[0], offset, limit)
	} else {
		job.Rows, err = s.readRows(job, offset, limit, errorsFirst && job.Counts.Failed > 0)
	}
	if err == nil && (job.Status == "applied" || job.Status == "preview" && job.Counts.Preserved+job.Counts.Duplicates > 0) {
		err = s.attachActivity(job)
	}
	return job, err
}

func (s *scope) readRows(job importJob, offset, limit int, errorsFirst bool) ([]importRow, error) {
	if offset >= job.Counts.Total {
		return nil, nil
	}
	limit = min(limit, job.Counts.Total-offset)
	if job.inline != nil {
		// Pre-migration jobs contain a single small JSON array.
		rows := job.inline
		if errorsFirst {
			rows = slices.Clone(rows)
			slices.SortStableFunc(rows, func(a, b importRow) int {
				switch {
				case a.Error != "" && b.Error == "":
					return -1
				case b.Error != "" && a.Error == "":
					return 1
				}
				return 0
			})
		}
		if len(rows) != job.Counts.Total {
			return nil, errIncompletePreview
		}
		return rows[offset : offset+limit], nil
	}
	query := "SELECT decision FROM pennyos.import_rows WHERE workspace_id=$1::uuid AND import_id=$2::uuid"
	// Bound the index range explicitly. Before PostgreSQL analyzes a new
	// import, LIMIT alone can cause a scan and sort of every remaining row.
	order := " AND position >= $3::bigint AND position < $3::bigint + $4::bigint ORDER BY position"
	if errorsFirst {
		order = " ORDER BY ((decision->>'action')='error') DESC,position OFFSET $3 LIMIT $4"
	}
	rows, err := s.tx.Query(s.ctx, query+order, s.workspace, job.ID, offset, limit)
	if err != nil {
		return nil, err
	}
	page, err := pgx.CollectRows(rows, pgx.RowTo[importRow])
	if err == nil && len(page) != limit {
		return nil, errIncompletePreview
	}
	return page, err
}

var errIncompletePreview = errors.New("incomplete import preview")

func (s *scope) appendRows(job *importJob, batch []importRow, rules ruleSet) error {
	if err := s.plan(job.AccountID, job.SourceID, batch); err != nil {
		return err
	}
	rules.suggest(batch, "import")
	_, err := s.tx.Exec(s.ctx, "INSERT INTO pennyos.import_rows(workspace_id,import_id,position,decision) "+
		"SELECT $1::uuid,$2::uuid,$3::bigint+ordinality-1,value FROM jsonb_array_elements($4::jsonb) WITH ORDINALITY",
		s.workspace, job.ID, job.Counts.Total, batch)
	if err != nil {
		return err
	}
	job.Counts.add(batch)
	return nil
}

// The workspace write lock covers both passes. Revalidate every decision
// before writing any activity, then commit all batches and the marker together.
func (s *scope) applyRows(job importJob, a *account) (bool, error) {
	if job.SourceID != a.authority("activity") {
		return false, nil
	}
	for offset := 0; offset < job.Counts.Total; offset += importBatchSize {
		rows, err := s.readRows(job, offset, importBatchSize, false)
		if err != nil {
			return false, err
		}
		current := slices.Clone(rows)
		if err := s.plan(job.AccountID, job.SourceID, current); err != nil {
			return false, err
		}
		if !reflect.DeepEqual(current, rows) {
			return false, nil
		}
	}
	for offset := 0; offset < job.Counts.Total; offset += importBatchSize {
		rows, err := s.readRows(job, offset, importBatchSize, false)
		if err != nil {
			return false, err
		}
		if err := s.persistRows(a, job.SourceID, job.ID, rows); err != nil {
			return false, err
		}
	}
	return true, nil
}
