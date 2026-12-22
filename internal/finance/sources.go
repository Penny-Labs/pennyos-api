package finance

import (
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

type source struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Reference string   `json:"reference"`
	Verified  bool     `json:"verified"`
	Fields    []string `json:"fields"`
}

func (c capabilities) fields() []string {
	fields := []string{"balance"}
	if c.Activity {
		fields = append(fields, "activity")
	}
	if c.Holdings {
		fields = append(fields, "holdings", "basis")
	}
	return fields
}

func (a *account) authority(field string) string {
	for _, source := range a.Sources {
		if slices.Contains(source.Fields, field) {
			return source.ID
		}
	}
	return ""
}

func (a *account) hasSource(id string, verified bool) bool {
	for _, src := range a.Sources {
		if src.ID == id && (!verified || src.Verified) {
			return true
		}
	}
	return false
}

func (s *scope) loadSources(ids []string, byID map[string]*account) error {
	rows, err := s.tx.Query(s.ctx, `SELECT account_id::text,id::text,label,reference,verified,fields
        FROM pennyos.account_sources WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
        ORDER BY label,id`, s.workspace, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var src source
		if err := rows.Scan(&id, &src.ID, &src.Label, &src.Reference, &src.Verified, &src.Fields); err != nil {
			return err
		}
		byID[id].Sources = append(byID[id].Sources, src)
	}
	return rows.Err()
}

func addSource(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		Label     string `json:"label"`
		Reference string `json:"reference"`
	}](r)
	if err != nil {
		return nil, err
	}
	label, ref := strings.TrimSpace(input.Label), strings.TrimSpace(input.Reference)
	if !validText(label, 80) || !validText(ref, 120) {
		return nil, invalid("invalid_source")
	}
	_, err = s.tx.Exec(s.ctx, `INSERT INTO pennyos.account_sources(workspace_id,account_id,mode,label,reference,verified)
        VALUES ($1::uuid,$2::uuid,$3,$4,$5,false)`, s.workspace, a.ID, s.mode, label, ref)
	if err != nil {
		return nil, err
	}
	return s.detail(a.ID)
}

func declineSource(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	id := chi.URLParam(r, "sourceId")
	if !a.hasSource(id, false) {
		return nil, missing
	}
	tag, err := s.tx.Exec(s.ctx, `DELETE FROM pennyos.account_sources
		WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND id=$3::uuid AND NOT verified`, s.workspace, a.ID, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, &problem{http.StatusConflict, "source_verified"}
	}
	return s.detail(a.ID)
}

// Confirm the match explicitly. Transfer only the requested authorities and
// keep prior observations, so the owner can switch any field back later.
func verifySource(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	id := chi.URLParam(r, "sourceId")
	if !a.hasSource(id, false) {
		return nil, missing
	}
	input, err := read[struct {
		Verified bool     `json:"verified"`
		Fields   []string `json:"fields"`
	}](r)
	if err != nil || !input.Verified || input.Fields == nil {
		return nil, invalid("invalid_source")
	}
	allowed := a.Capabilities.fields()
	for _, field := range input.Fields {
		if !slices.Contains(allowed, field) {
			return nil, invalid("invalid_source_field")
		}
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.account_sources SET fields=ARRAY(
        SELECT f FROM unnest(fields) AS f WHERE NOT f=ANY($1::text[]))
        WHERE workspace_id=$2::uuid AND account_id=$3::uuid AND id<>$4::uuid`, input.Fields, s.workspace, a.ID, id)
	if err != nil {
		return nil, err
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.account_sources SET verified=true,fields=ARRAY(
        SELECT DISTINCT f FROM unnest(fields || $1::text[]) AS f ORDER BY f)
        WHERE workspace_id=$2::uuid AND account_id=$3::uuid AND id=$4::uuid`, input.Fields, s.workspace, a.ID, id)
	if err != nil {
		return nil, err
	}
	return s.detail(a.ID)
}
