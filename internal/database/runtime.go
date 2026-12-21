package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CheckRuntime rejects a connection that could bypass the workspace policies.
func CheckRuntime(ctx context.Context, conn *pgx.Conn) error {
	const query = `SELECT session_user = 'pennyos_runtime' AND current_user = session_user
		AND NOT EXISTS (
			SELECT FROM pg_roles
			WHERE pg_has_role(session_user, oid, 'MEMBER')
			  AND (rolname <> session_user OR rolsuper OR rolbypassrls OR rolcreaterole OR rolreplication OR rolcreatedb)
		) AND NOT EXISTS (
			SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'pennyos' AND pg_has_role(session_user, c.relowner, 'MEMBER')
		) AND NOT EXISTS (
			SELECT FROM pg_namespace n
			WHERE n.nspname = 'pennyos'
			  AND (pg_has_role(session_user, n.nspowner, 'MEMBER')
				OR has_schema_privilege(session_user, n.oid, 'CREATE'))
		)`
	var safe bool
	if err := conn.QueryRow(ctx, query).Scan(&safe); err != nil || !safe {
		return errors.New("database connection requires the restricted pennyos_runtime login")
	}
	return nil
}

// ProvisionRuntime configures the login used by the API. Run it with the
// database bootstrap credential before applying the Phase 1 migration.
func ProvisionRuntime(ctx context.Context, admin *pgxpool.Config, password string) error {
	if admin == nil || password == "" {
		return errors.New("database URL and runtime password are required")
	}
	conn, err := pgx.ConnectConfig(ctx, admin.ConnConfig)
	if err != nil {
		return errors.New("connect to PostgreSQL for runtime role setup")
	}
	defer func() { _ = conn.Close(ctx) }()

	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(70924482835621)`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = 'pennyos_runtime')`).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		var statement string
		if err := tx.QueryRow(ctx, `SELECT format(
			'CREATE ROLE pennyos_runtime WITH LOGIN NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS NOINHERIT PASSWORD %L',
			$1::text)`, password).Scan(&statement); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, statement)
		return err
	})
	if err != nil {
		return errors.New("configure the restricted PostgreSQL runtime login")
	}
	// Roles are shared across databases on a PostgreSQL cluster. Confirm the
	// supplied login works without rotating an existing role's password.
	runtimeConfig := admin.ConnConfig.Copy()
	runtimeConfig.User = "pennyos_runtime"
	runtimeConfig.Password = password
	runtimeConn, err := pgx.ConnectConfig(ctx, runtimeConfig)
	if err != nil {
		return errors.New("connect with the existing pennyos_runtime login and supplied password")
	}
	defer func() { _ = runtimeConn.Close(ctx) }()
	return CheckRuntime(ctx, runtimeConn)
}
