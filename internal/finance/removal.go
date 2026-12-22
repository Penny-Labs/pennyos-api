package finance

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func removedTransactions(s *scope, _ *http.Request) (any, error) {
	p, err := s.selectPeriod()
	if err != nil {
		return nil, err
	}
	offset, err := pageNumber(s.query, "offset", 0)
	if err != nil {
		return nil, err
	}
	limit, err := pageNumber(s.query, "limit", 25)
	if err != nil || limit < 1 || limit > 500 {
		return nil, invalid("invalid_selection")
	}
	return s.activityFor(p.accounts, p.From, p.Through, activityFilter{removed: true, offset: offset, limit: &limit})
}

func changeTransactionRemoval(s *scope, r *http.Request) (any, error) {
	input, err := read[struct {
		ReviewKey string `json:"reviewKey"`
		Removed   *bool  `json:"removed"`
	}](r)
	if err != nil || input.Removed == nil || input.ReviewKey == "" {
		return nil, invalid("invalid_request")
	}

	// The workspace write lock protects the reviewed version and source
	// through the update. Hiding a manual entry keeps its retry key reserved.
	e, err := s.transactionInState(chi.URLParam(r, "entryId"), !*input.Removed)
	if err != nil {
		return nil, err
	}
	if input.ReviewKey != e.ReviewKey {
		return nil, &problem{http.StatusConflict, "transaction_changed"}
	}
	if e.ImportID != "" {
		return nil, invalid("imported_transaction")
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.activity
        SET removed_at=CASE WHEN $3 THEN clock_timestamp() END,detail_version=detail_version+1
        WHERE workspace_id=$1::uuid AND id=$2::uuid`, s.workspace, e.ID, *input.Removed)
	return map[string]string{"id": e.ID}, err
}
