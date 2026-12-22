package identity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type features struct {
	Personal  bool `json:"personal"`
	Household bool `json:"household"`
	Business  bool `json:"business"`
}

type workspaceContext struct {
	UserID      string   `json:"userId"`
	WorkspaceID string   `json:"workspaceId"`
	Name        string   `json:"name"`
	Features    features `json:"features"`
}

func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 80 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func provisionWorkspace(ctx context.Context, tx pgx.Tx, user, name string) (workspaceContext, error) {
	view := workspaceContext{UserID: user, Name: name, Features: features{Personal: true}}
	err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&view.WorkspaceID)
	if err != nil {
		return view, err
	}
	if _, err = tx.Exec(ctx, `SELECT set_config('pennyos.user_id', $1, true), set_config('pennyos.workspace_id', $2, true)`, user, view.WorkspaceID); err != nil {
		return view, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO pennyos.workspaces(id,owner_id,name) VALUES ($1::uuid,$2::uuid,$3)`, view.WorkspaceID, user, name)
	if err != nil {
		var constraint *pgconn.PgError
		if errors.As(err, &constraint) && constraint.ConstraintName == "workspace_name" {
			return view, errConflict
		}
		return view, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO pennyos.memberships(workspace_id,user_id) VALUES ($1::uuid,$2::uuid)`, view.WorkspaceID, user)
	return view, err
}

func scopedWorkspace(ctx context.Context, tx pgx.Tx, user, requested string) (string, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('pennyos.user_id',$1,true)`, user); err != nil {
		return "", err
	}
	var workspace string
	err := tx.QueryRow(ctx, `SELECT w.id::text FROM pennyos.workspaces w
        JOIN pennyos.memberships m ON w.id=m.workspace_id AND w.owner_id=m.user_id
        WHERE m.user_id=$1::uuid AND m.revoked_at IS NULL AND ($2='' OR w.id::text=$2)
        ORDER BY w.created_at,w.id LIMIT 1`, user, requested).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errForbidden
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `SELECT set_config('pennyos.workspace_id',$1,true)`, workspace)
	return workspace, err
}

func (s *Service) inWorkspace(ctx context.Context, p principal, fresh bool, run func(pgx.Tx, string) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := requireSession(ctx, tx, p, fresh); err != nil {
			return err
		}
		workspace, err := scopedWorkspace(ctx, tx, p.userID, p.workspaceID)
		if err != nil {
			return err
		}
		return run(tx, workspace)
	})
}

func (s *Service) workspace(ctx context.Context, p principal) (workspaceContext, error) {
	view := workspaceContext{UserID: p.userID, Features: features{Personal: true}}
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, id string) error {
		view.WorkspaceID = id
		return tx.QueryRow(ctx, `SELECT name,household,business FROM pennyos.workspaces WHERE id=$1::uuid`, id).
			Scan(&view.Name, &view.Features.Household, &view.Features.Business)
	})
	return view, err
}

func (s *Service) listWorkspaces(w http.ResponseWriter, r *http.Request, p principal) error {
	ctx := r.Context()
	views := []workspaceContext{}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := requireSession(ctx, tx, p, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('pennyos.user_id',$1,true)`, p.userID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT w.id::text,w.name,w.household,w.business
            FROM pennyos.workspaces w JOIN pennyos.memberships m ON m.workspace_id=w.id
            WHERE m.user_id=$1::uuid AND m.revoked_at IS NULL ORDER BY w.created_at,w.id`, p.userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v := workspaceContext{UserID: p.userID, Features: features{Personal: true}}
			if err := rows.Scan(&v.WorkspaceID, &v.Name, &v.Features.Household, &v.Features.Business); err != nil {
				return err
			}
			views = append(views, v)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, views)
	return nil
}

func (s *Service) createWorkspace(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[struct {
		Name string `json:"name"`
	}](w, r)
	name := strings.TrimSpace(input.Name)
	if err != nil || !validName(name) {
		return errInvalid
	}
	var view workspaceContext
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := requireSession(ctx, tx, p, false); err != nil {
			return err
		}
		view, err = provisionWorkspace(ctx, tx, p.userID, name)
		return err
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, view)
	return nil
}

func (s *Service) configureFeature(w http.ResponseWriter, r *http.Request, p principal) error {
	feature := chi.URLParam(r, "feature")
	if feature != "household" && feature != "business" {
		return errNotFound
	}
	input, err := readJSON[struct {
		Enabled  *bool `json:"enabled"`
		Previous *bool `json:"previous"`
	}](w, r)
	if err != nil || input.Enabled == nil || input.Previous == nil {
		return errInvalid
	}
	ctx := r.Context()
	updated := features{Personal: true}
	err = s.inWorkspace(ctx, p, false, func(tx pgx.Tx, id string) error {
		err := tx.QueryRow(ctx, `UPDATE pennyos.workspaces SET
            household=CASE WHEN $1='household' THEN $2 ELSE household END,
            business=CASE WHEN $1='business' THEN $2 ELSE business END
            WHERE id=$3::uuid AND (CASE WHEN $1='household' THEN household ELSE business END)=$4
            RETURNING household,business`, feature, *input.Enabled, id, *input.Previous).
			Scan(&updated.Household, &updated.Business)
		if errors.Is(err, pgx.ErrNoRows) {
			return errConflict
		}
		return err
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, updated)
	return nil
}

func (s *Service) logoutAll(w http.ResponseWriter, r *http.Request, p principal) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, p.userID); err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, false); err != nil {
			return err
		}
		return revokeCredentials(ctx, tx, p.userID)
	})
	if err == nil {
		s.session(w, "", false)
	}
	return err
}
