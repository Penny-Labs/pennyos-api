package finance

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func archivedAccounts(s *scope, _ *http.Request) (any, error) {
	return s.accountList("", true)
}

func archiveAccount(s *scope, r *http.Request) (any, error) {
	if _, err := read[struct{}](r); err != nil {
		return nil, err
	}
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	// Check every view of this workspace and mode, including plans outside
	// the selection. Removing a joint account must not break a household plan.
	var linkedDebt, linkedPlan bool
	err = s.tx.QueryRow(s.ctx, `SELECT
    EXISTS (SELECT FROM pennyos.accounts WHERE workspace_id=$1 AND embedded_in=$2::uuid),
    EXISTS (SELECT FROM pennyos.workspace_plans
        WHERE workspace_id=$1 AND mode=$3 AND section='schedule'
        AND (data->'items' @> jsonb_build_array(jsonb_build_object('accountId',$2::uuid::text))
          OR data->'goals' @> jsonb_build_array(jsonb_build_object('accountId',$2::uuid::text))))`, s.workspace, a.ID, s.mode).Scan(&linkedDebt, &linkedPlan)
	if err != nil {
		return nil, err
	}
	if linkedDebt || a.EmbeddedIn != "" {
		return nil, invalid("archive_linked_debt")
	}
	if linkedPlan {
		return nil, invalid("archive_linked_plan")
	}
	return s.changeArchive(a.ID, true)
}

func restoreAccount(s *scope, r *http.Request) (any, error) {
	if _, err := read[struct{}](r); err != nil {
		return nil, err
	}
	id := chi.URLParam(r, "accountId")
	accounts, err := s.accountList(id, true)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, missing
	}
	return s.changeArchive(id, false)
}

func (s *scope) changeArchive(id string, archive bool) (any, error) {
	tag, err := s.tx.Exec(s.ctx, `UPDATE pennyos.accounts
    SET archived_at=CASE WHEN $4 THEN clock_timestamp() END
    WHERE workspace_id=$1 AND id=$2 AND mode=$3 AND (archived_at IS NULL)=$4`, s.workspace, id, s.mode, archive)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, conflict
	}
	return map[string]string{"id": id}, nil
}
