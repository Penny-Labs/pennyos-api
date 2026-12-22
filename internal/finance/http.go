// Package finance owns manual and imported financial records. All operations
// run under the authenticated workspace transaction, including direct-ID reads.
package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/penny-labs/pennyos-api/internal/identity"
	"github.com/penny-labs/pennyos-api/internal/institution"
)

type scope struct {
	ctx                          context.Context
	tx                           pgx.Tx
	workspace, user, mode, today string
	household, business          bool
	query                        url.Values
	views                        map[string]bool
	businesses                   []business
}

type operation func(*scope, *http.Request) (any, error)

type problem struct {
	status int
	code   string
}

func (p *problem) Error() string { return p.code }
func invalid(code string) error  { return &problem{http.StatusBadRequest, code} }

var (
	missing  = &problem{http.StatusNotFound, "not_found"}
	disabled = &problem{http.StatusForbidden, "context_disabled"}
	conflict = &problem{http.StatusConflict, "conflict"}
)

func Register(router chi.Router, access *identity.Service) {
	router.Route("/workspaces/{workspaceId}/finance", func(r chi.Router) {
		r.Get("/institutions/{institutionId}/icon", institutionIcon(access, institution.NewClient()))
		handle := func(method, path string, status int, fn operation) {
			r.Method(method, path, handler(access, status, fn))
		}
		handle("GET", "/overview", 200, getOverview)
		handle("GET", "/balance-sheet", 200, getBalanceSheet)
		handle("GET", "/activity", 200, getActivity)
		handle("GET", "/portfolio-income", 200, getPortfolioIncome)
		handle("GET", "/portfolio-targets", 200, getPortfolioTargets)
		handle("PUT", "/portfolio-targets", 200, savePortfolioTargets)
		handle("GET", "/planning", 200, getPlanning)
		handle("GET", "/budget-history", 200, getBudgetHistory)
		handle("PUT", "/planning", 200, savePlanning)
		handle("GET", "/labels", 200, listLabels)
		handle("GET", "/schedule", 200, getSchedule)
		handle("PUT", "/schedule", 200, saveSchedule)
		handle("GET", "/expense-alerts", 200, getExpenseAlerts)
		handle("GET", "/alert-state", 200, getAlertState)
		handle("PUT", "/alert-state", 200, saveAlertState)
		handle("GET", "/recurring", 200, recurringSuggestions)
		handle("GET", "/credit", 200, getCredit)
		handle("PUT", "/credit", 200, saveCredit)
		handle("GET", "/businesses", 200, listBusinesses)
		handle("POST", "/businesses", 201, createBusiness)
		handle("PUT", "/businesses/{businessId}", 200, editBusiness)
		handle("GET", "/accounts", 200, listAccounts)
		handle("POST", "/accounts", 201, createAccount)
		handle("GET", "/accounts/archived", 200, archivedAccounts)
		handle("POST", "/accounts/{accountId}/archive", 200, archiveAccount)
		handle("POST", "/accounts/{accountId}/restore", 200, restoreAccount)
		handle("GET", "/accounts/{accountId}", 200, getAccount)
		handle("GET", "/accounts/{accountId}/balance-check", 200, getBalanceCheck)
		handle("PUT", "/accounts/{accountId}", 200, editAccount)
		handle("POST", "/accounts/{accountId}/sources", 201, addSource)
		handle("PUT", "/accounts/{accountId}/sources/{sourceId}", 200, verifySource)
		handle("DELETE", "/accounts/{accountId}/sources/{sourceId}", 200, declineSource)
		handle("POST", "/accounts/{accountId}/valuations", 201, addValuation)
		handle("POST", "/accounts/{accountId}/positions", 201, addPositions)
		handle("POST", "/accounts/{accountId}/transactions", 201, addTransaction)
		handle("GET", "/accounts/{accountId}/transactions", 200, accountTransactions)
		handle("GET", "/accounts/{accountId}/categories", 200, accountCategories)
		handle("POST", "/transactions/batch", 200, editTransactions)
		handle("GET", "/transactions/removed", 200, removedTransactions)
		handle("PUT", "/transactions/{entryId}/removal", 200, changeTransactionRemoval)
		handle("GET", "/transactions/{entryId}", 200, getTransaction)
		handle("PUT", "/transactions/{entryId}/details", 200, editTransactionDetails)
		handle("PUT", "/transactions/{entryId}/splits", 200, editSplits)
		handle("PUT", "/transactions/{entryId}/classification", 200, correctTransaction)
		handle("GET", "/rules", 200, listRules)
		handle("POST", "/rules/test", 200, testRule)
		handle("POST", "/rules", 201, saveRule)
		handle("PUT", "/rules/{ruleId}", 200, saveRule)
		handle("DELETE", "/rules/{ruleId}", 200, deleteRule)
		handle("POST", "/accounts/{accountId}/imports/uploads", 200, uploadStatement)
		handle("DELETE", "/accounts/{accountId}/imports/uploads/{uploadId}", 200, discardStatement)
		handle("POST", "/accounts/{accountId}/imports/inspect", 200, inspectImport)
		handle("GET", "/accounts/{accountId}/imports/mappings", 200, getMappings)
		handle("POST", "/accounts/{accountId}/imports/mappings", 200, changeMapping)
		handle("POST", "/accounts/{accountId}/imports", 201, previewImport)
		handle("GET", "/imports", 200, recentImports)
		handle("GET", "/imports/{importId}", 200, readImport)
		handle("DELETE", "/imports/{importId}", 200, discardImport)
		handle("PUT", "/imports/{importId}/classification", 200, editPreview)
		handle("POST", "/imports/{importId}/apply", 200, applyImport)
	})
}

func institutionIcon(access *identity.Service, client *institution.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		// Finish the access check and release the database connection before
		// waiting on a public website. No account record is read or sent.
		if err := access.WithinWorkspace(r, func(pgx.Tx, string) error { return nil }); err != nil {
			writeError(w, err)
			return
		}
		icon, err := client.Fetch(r.Context(), chi.URLParam(r, "institutionId"))
		if err != nil {
			writeError(w, missing)
			return
		}
		w.Header().Set("Content-Type", icon.Type)
		_, _ = w.Write(icon.Data)
	}
}

func handler(access *identity.Service, status int, fn operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Bound the request before opening a write transaction.
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" {
				writeError(w, invalid("invalid_request"))
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
			if err != nil {
				writeError(w, &problem{http.StatusRequestEntityTooLarge, "request_too_large"})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		var result any
		err := access.WithinWorkspace(r, func(tx pgx.Tx, id string) error {
			// URL.Query silently discards malformed fields. Avoid turning a bad
			// sample-mode link or repeated account filter into a broader request.
			query, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil {
				return invalid("invalid_selection")
			}
			for _, key := range []string{"mode", "views", "accounts", "from", "through"} {
				if values, ok := query[key]; ok && (len(values) != 1 || values[0] == "") {
					return invalid("invalid_selection")
				}
			}
			s := &scope{ctx: r.Context(), tx: tx, workspace: id, query: query, today: time.Now().UTC().Format(time.DateOnly)}
			s.mode = s.query.Get("mode")
			if s.mode == "" {
				s.mode = "actual"
			}
			if s.mode != "actual" && s.mode != "fixture" {
				return invalid("invalid_mode")
			}
			// Serialize writes per workspace. Read locks keep feature choices,
			// mappings and statement sets consistent for the whole response.
			lock := " FOR SHARE"
			if r.Method != http.MethodGet {
				lock = " FOR UPDATE"
			}
			err = tx.QueryRow(s.ctx, `SELECT household,business,current_setting('pennyos.user_id') FROM pennyos.workspaces WHERE id=$1::uuid`+lock, id).Scan(&s.household, &s.business, &s.user)
			if err != nil {
				return err
			}
			if err = s.validateSelection(); err != nil {
				return err
			}
			result, err = fn(s, r)
			return err
		})
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if report, ok := result.(activityReport); ok {
			_ = report.writeJSON(w)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	}
}

func writeError(w http.ResponseWriter, err error) {
	var p *problem
	var constraint *pgconn.PgError
	switch {
	case errors.As(err, &p):
	case errors.Is(err, pgx.ErrNoRows):
		p = missing
	case errors.As(err, &constraint) && constraint.Code == "23505":
		p = conflict
	default:
		identity.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(p.status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": p.code})
}

func read[T any](r *http.Request) (T, error) {
	var input T
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return input, invalid("invalid_request")
	}
	return input, nil
}
