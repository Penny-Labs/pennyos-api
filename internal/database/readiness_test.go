package database

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

func TestReadinessRequiresLatestMigration(t *testing.T) {
	paths, err := fs.Glob(migrationFiles, "migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	// The migrations have zero-padded version numbers and Glob sorts by name.
	latest := paths[len(paths)-1]
	if !strings.HasPrefix(latest, fmt.Sprintf("migrations/%06d_", requiredSchemaVersion)) {
		t.Fatalf("readiness requires version %d, latest migration is %s", requiredSchemaVersion, latest)
	}
}
