package database

import (
	"embed"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4"
	migratepgx "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

const (
	migrationSchema = "public"
	migrationTable  = "pennyos_schema_migrations"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrateUp applies pending migrations from the API binary.
func MigrateUp(poolConfig *pgxpool.Config) error {
	if poolConfig == nil {
		return errors.New("PENNYOS_DATABASE_URL is required for migrations")
	}
	source, err := iofs.New(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	defer func() { _ = source.Close() }()

	connConfig := poolConfig.ConnConfig.Copy()
	connConfig.RuntimeParams["lock_timeout"] = "10s"
	db := stdlib.OpenDB(*connConfig)
	driver, err := migratepgx.WithInstance(db, &migratepgx.Config{
		SchemaName:       migrationSchema,
		MigrationsTable:  migrationTable,
		StatementTimeout: 30 * time.Second,
	})
	if err != nil {
		_ = db.Close()
		return errors.New("could not connect to PostgreSQL or initialize the migration ledger")
	}
	defer func() { _ = driver.Close() }()

	runner, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		return errors.New("could not initialize the migration runner")
	}
	err = runner.Up()
	if err == nil || errors.Is(err, migrate.ErrNoChange) {
		return nil
	}
	var dirty migrate.ErrDirty
	if errors.As(err, &dirty) {
		return fmt.Errorf("database migration version %d is dirty and requires recovery", dirty.Version)
	}
	return errors.New("could not apply database migrations; check the migration ledger before retrying")
}
