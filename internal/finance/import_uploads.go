package finance

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type uploadPart struct {
	SourceID string `json:"sourceId"`
	UploadID string `json:"uploadId,omitempty"`
	Part     int    `json:"part"`
	Content  string `json:"content"`
	Final    bool   `json:"final"`
}

type uploadProgress struct {
	ID       string `json:"uploadId"`
	Parts    int    `json:"parts"`
	Complete bool   `json:"complete"`
}

var uploadUnavailable = &problem{http.StatusConflict, "upload_unavailable"}

// Append only the next numbered part. A completed upload is immutable, so
// retries, missing parts and concurrent clients cannot silently change a file.
func uploadStatement(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	part, err := read[uploadPart](r)
	if err != nil {
		return nil, err
	}
	if part.SourceID == "" || part.SourceID != a.authority("activity") {
		return nil, invalid("activity_source_required")
	}
	if part.Content == "" || strings.ContainsRune(part.Content, 0) || part.Part < 0 || (part.Part == 0) != (part.UploadID == "") {
		return nil, invalid("invalid_request")
	}
	if part.Part == 0 {
		err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.import_uploads(workspace_id,account_id,source_id)
			VALUES ($1::uuid,$2::uuid,$3::uuid) RETURNING id::text`, s.workspace, a.ID, part.SourceID).Scan(&part.UploadID)
		if err != nil {
			return nil, err
		}
	}
	result := uploadProgress{ID: part.UploadID, Complete: part.Final}
	err = s.tx.QueryRow(s.ctx, `UPDATE pennyos.import_uploads SET parts=parts+1,complete=$5,expires_at=now()+interval '1 hour'
		WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND source_id=$3::uuid AND id::text=$4
		AND parts=$6 AND NOT complete AND expires_at>now() RETURNING parts`,
		s.workspace, a.ID, part.SourceID, part.UploadID, part.Final, part.Part).Scan(&result.Parts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, uploadUnavailable
	}
	if err != nil {
		return nil, err
	}
	_, err = s.tx.Exec(s.ctx, `INSERT INTO pennyos.import_parts(workspace_id,upload_id,part,content)
		VALUES ($1::uuid,$2::uuid,$3,$4)`, s.workspace, part.UploadID, part.Part, part.Content)
	return result, err
}

func (s *scope) discardUpload(accountID, uploadID string) error {
	_, err := s.tx.Exec(s.ctx, `DELETE FROM pennyos.import_uploads
		WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND id::text=$3`, s.workspace, accountID, uploadID)
	return err
}

func discardStatement(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	err = s.discardUpload(a.ID, chi.URLParam(r, "uploadId"))
	return map[string]bool{"discarded": true}, err
}

// ExpireUploads removes abandoned drafts even when their owners never sign
// back in. Access expires independently of the collection interval.
func ExpireUploads(ctx context.Context, pool *pgxpool.Pool, logger logr.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := pool.Exec(ctx, "SELECT pennyos.expire_import_uploads()"); err != nil && ctx.Err() == nil {
				logger.Error(err, "remove expired statement uploads")
			}
		}
	}
}

func (s *scope) openUpload(a *account, input *importInput) error {
	var parts int
	err := s.tx.QueryRow(s.ctx, `UPDATE pennyos.import_uploads SET expires_at=now()+interval '1 hour'
		WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND source_id=$3::uuid AND id::text=$4
		AND complete AND expires_at>now() RETURNING parts`,
		s.workspace, a.ID, input.SourceID, input.UploadID).Scan(&parts)
	if errors.Is(err, pgx.ErrNoRows) {
		return uploadUnavailable
	}
	if err != nil {
		return err
	}
	input.open = func() io.Reader { return &uploadReader{s: s, id: input.UploadID, parts: parts} }
	// Use a transaction-private index for file-wide duplicate detection and
	// occurrence numbers. Its working set can spill to disk as files grow.
	_, err = s.tx.Exec(s.ctx, `CREATE TEMP TABLE import_keys (
		entry_key text PRIMARY KEY, occurrences bigint NOT NULL
	) ON COMMIT DROP`)
	input.prior = s.priorOccurrences
	return err
}

// Finish each query before yielding bytes, leaving the transaction available
// to plan and store batches even when a quoted field spans multiple parts.
type uploadReader struct {
	s           *scope
	id          string
	parts, next int
	pending     string
}

func (r *uploadReader) Read(p []byte) (int, error) {
	if r.pending == "" {
		if r.next == r.parts {
			return 0, io.EOF
		}
		err := r.s.tx.QueryRow(r.s.ctx, `SELECT content FROM pennyos.import_parts
			WHERE workspace_id=$1::uuid AND upload_id=$2::uuid AND part=$3`,
			r.s.workspace, r.id, r.next).Scan(&r.pending)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, uploadUnavailable
		}
		if err != nil {
			return 0, err
		}
		r.next++
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func (s *scope) priorOccurrences(keys []string) (map[string]int, error) {
	rows, err := s.tx.Query(s.ctx, `WITH batch AS (
		SELECT entry_key,count(*) AS n FROM unnest($1::text[]) AS b(entry_key) GROUP BY entry_key
	), updated AS (
		INSERT INTO pg_temp.import_keys AS k SELECT * FROM batch
		ON CONFLICT (entry_key) DO UPDATE SET occurrences=k.occurrences+excluded.occurrences
		RETURNING entry_key,occurrences
	)
	SELECT entry_key,occurrences-n FROM updated JOIN batch USING (entry_key)`, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prior := make(map[string]int, len(keys))
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return nil, err
		}
		prior[key] = n
	}
	return prior, rows.Err()
}
