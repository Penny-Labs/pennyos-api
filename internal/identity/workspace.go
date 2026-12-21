package identity

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/jackc/pgx/v5"
)

func provisionWorkspace(ctx context.Context, tx pgx.Tx, user string) error {
	var workspace string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&workspace); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('pennyos.user_id', $1, true), set_config('pennyos.workspace_id', $2, true)`, user, workspace); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pennyos.workspaces(id, owner_id) VALUES ($1::uuid, $2::uuid)`, workspace, user); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO pennyos.memberships(workspace_id, user_id) VALUES ($1::uuid, $2::uuid)`, workspace, user)
	return err
}

func scopedWorkspace(ctx context.Context, tx pgx.Tx, user string) (string, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('pennyos.user_id', $1, true)`, user); err != nil {
		return "", err
	}
	var workspace string
	err := tx.QueryRow(ctx, `SELECT workspace_id::text FROM pennyos.memberships
		WHERE user_id = $1::uuid AND revoked_at IS NULL`, user).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errForbidden
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `SELECT set_config('pennyos.workspace_id', $1, true)`, workspace)
	return workspace, err
}

func (s *Service) inWorkspace(ctx context.Context, p principal, fresh bool, run func(pgx.Tx, string) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := requireSession(ctx, tx, p, fresh); err != nil {
			return err
		}
		workspace, err := scopedWorkspace(ctx, tx, p.userID)
		if err != nil {
			return err
		}
		return run(tx, workspace)
	})
}

type features struct {
	Personal  bool `json:"personal"`
	Household bool `json:"household"`
	Business  bool `json:"business"`
}

type workspaceContext struct {
	UserID      string   `json:"userId"`
	WorkspaceID string   `json:"workspaceId"`
	Features    features `json:"features"`
}

func (s *Service) workspace(ctx context.Context, p principal) (workspaceContext, error) {
	result := workspaceContext{UserID: p.userID, Features: features{Personal: true}}
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, workspace string) error {
		result.WorkspaceID = workspace
		return tx.QueryRow(ctx, `SELECT household, business FROM pennyos.workspaces WHERE id = $1::uuid`, workspace).
			Scan(&result.Features.Household, &result.Features.Business)
	})
	return result, err
}

func (s *Service) activateFeature(ctx context.Context, p principal, feature string) (features, error) {
	updated := features{Personal: true}
	if feature != "household" && feature != "business" {
		return updated, errNotFound
	}
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, workspace string) error {
		return tx.QueryRow(ctx, `UPDATE pennyos.workspaces
			SET household = household OR $1 = 'household', business = business OR $1 = 'business'
			WHERE id = $2::uuid RETURNING household, business`, feature, workspace).
			Scan(&updated.Household, &updated.Business)
	})
	return updated, err
}

type connection struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Revoked bool   `json:"revoked"`
}

func (s *Service) listConnections(ctx context.Context, p principal) ([]connection, error) {
	result := []connection{}
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, workspace string) error {
		rows, err := tx.Query(ctx, `SELECT id::text, label, revoked_at IS NOT NULL FROM pennyos.connections
			WHERE workspace_id = $1::uuid ORDER BY id`, workspace)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item connection
			if err := rows.Scan(&item.ID, &item.Label, &item.Revoked); err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	return result, err
}

func readConnection(ctx context.Context, tx pgx.Tx, workspace, id string, lock bool) (connection, error) {
	query := `SELECT id::text, label, revoked_at IS NOT NULL FROM pennyos.connections
		WHERE workspace_id = $1::uuid AND id::text = $2`
	if lock {
		query += ` FOR UPDATE`
	}
	var item connection
	err := tx.QueryRow(ctx, query, workspace, id).Scan(&item.ID, &item.Label, &item.Revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, errNotFound
	}
	return item, err
}

func (s *Service) connection(ctx context.Context, p principal, id string) (connection, error) {
	var item connection
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, workspace string) error {
		var err error
		item, err = readConnection(ctx, tx, workspace, id, false)
		return err
	})
	return item, err
}

func (s *Service) createConnection(ctx context.Context, p principal, label string) (connection, error) {
	item := connection{Label: label}
	err := s.inWorkspace(ctx, p, true, func(tx pgx.Tx, workspace string) error {
		err := tx.QueryRow(ctx, `INSERT INTO pennyos.connections(workspace_id, label)
			VALUES ($1::uuid, $2) RETURNING id::text`, workspace, label).Scan(&item.ID)
		if err != nil {
			return err
		}
		return s.replaceFixtureSecret(ctx, tx, workspace, item.ID)
	})
	return item, err
}

func (s *Service) replaceFixtureSecret(ctx context.Context, tx pgx.Tx, workspace, id string) error {
	ciphertext := s.seal("connection:"+workspace+":"+id, []byte(rand.Text()))
	_, err := tx.Exec(ctx, `INSERT INTO pennyos.connection_credentials(workspace_id, connection_id, ciphertext)
		VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT (workspace_id, connection_id)
		DO UPDATE SET ciphertext = EXCLUDED.ciphertext`, workspace, id, ciphertext)
	return err
}

func (s *Service) modifyConnection(ctx context.Context, p principal, id string, revoke bool) error {
	return s.inWorkspace(ctx, p, true, func(tx pgx.Tx, workspace string) error {
		item, err := readConnection(ctx, tx, workspace, id, true)
		if err != nil {
			return err
		}
		if !revoke {
			if item.Revoked {
				return errNotFound
			}
			return s.replaceFixtureSecret(ctx, tx, workspace, id)
		}
		if _, err := tx.Exec(ctx, `UPDATE pennyos.connections SET revoked_at = COALESCE(revoked_at, now())
			WHERE workspace_id = $1::uuid AND id = $2::uuid`, workspace, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM pennyos.connection_credentials
			WHERE workspace_id = $1::uuid AND connection_id = $2::uuid`, workspace, id)
		return err
	})
}

// ReadIntent is produced after an authorized request. It contains only identity
// and connection references, and represents a read of a fixture connection.
type ReadIntent struct {
	userID, workspaceID, connectionID string
}

func (s *Service) newReadIntent(ctx context.Context, p principal, id string) (ReadIntent, error) {
	var intent ReadIntent
	err := s.inWorkspace(ctx, p, false, func(tx pgx.Tx, workspace string) error {
		item, err := readConnection(ctx, tx, workspace, id, false)
		if err != nil {
			return err
		}
		if item.Revoked {
			return errNotFound
		}
		intent = ReadIntent{p.userID, workspace, item.ID}
		return nil
	})
	return intent, err
}

// executeFixtureRead reauthorizes the intent before touching the secret. It
// consumes the synthetic credential inside the service.
func (s *Service) executeFixtureRead(ctx context.Context, intent ReadIntent) error {
	if intent.userID == "" || intent.workspaceID == "" || intent.connectionID == "" {
		return errForbidden
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		workspace, err := scopedWorkspace(ctx, tx, intent.userID)
		if err != nil {
			return err
		}
		if workspace != intent.workspaceID {
			return errForbidden
		}
		item, err := readConnection(ctx, tx, workspace, intent.connectionID, true)
		if err != nil {
			return err
		}
		if item.Revoked {
			return errForbidden
		}
		var ciphertext []byte
		err = tx.QueryRow(ctx, `SELECT ciphertext FROM pennyos.connection_credentials
			WHERE workspace_id = $1::uuid AND connection_id = $2::uuid`, workspace, item.ID).Scan(&ciphertext)
		if errors.Is(err, pgx.ErrNoRows) {
			return errForbidden
		}
		if err != nil {
			return err
		}
		credential, err := s.open("connection:"+workspace+":"+item.ID, ciphertext)
		if err != nil {
			return err
		}
		clear(credential)
		return nil
	})
}
