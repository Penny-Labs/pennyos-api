package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

const requiredSchemaVersion = 16

var errSchemaNotReady = errors.New("database schema is not ready")

// CheckReady checks the migration ledger and PennyOS schema on a live connection.
func CheckReady(ctx context.Context, pool *pgxpool.Pool) error {
	const query = `SELECT version >= $1 AND NOT dirty AND to_regnamespace('pennyos') IS NOT NULL
		FROM ` + migrationSchema + `.` + migrationTable

	var ready bool
	if err := pool.QueryRow(ctx, query, requiredSchemaVersion).Scan(&ready); err != nil || !ready {
		return errSchemaNotReady
	}
	return nil
}
