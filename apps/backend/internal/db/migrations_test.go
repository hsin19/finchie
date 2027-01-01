package db_test

import (
	"errors"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hsin19/finchie/apps/backend/internal/db"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// ran is a migrated database whose record says that it ran migrations 1 to last, one by one, and nothing else.
func ran(t *testing.T, last int64) *pgxpool.Pool {
	t.Helper()
	pool := testdb.Empty(t)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "TRUNCATE goose_db_version"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO goose_db_version (version_id, is_applied) SELECT v, true FROM generate_series(0, $1::bigint) v`, last); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestABackendRefusesADatabaseANewerOneMigrated(t *testing.T) {
	// As a later backend would have left it: a version this one has no migration for.
	if err := db.Migrate(t.Context(), ran(t, 999)); !errors.Is(err, db.ErrSchemaNewer) {
		t.Fatalf("err = %v, want ErrSchemaNewer", err)
	}
}

func TestADatabaseThatRanWhatTheBaselineReplacesStartsAsBefore(t *testing.T) {
	pool := testdb.Empty(t)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	newest, err := db.SchemaVersion(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(t.Context(), ran(t, newest)); err != nil {
		t.Fatalf("err = %v, want nothing to do", err)
	}
}

func TestADatabaseFromBeforeTheBaselineIsToldWhichReleaseToGoThrough(t *testing.T) {
	err := db.Migrate(t.Context(), ran(t, 1))
	if !errors.Is(err, db.ErrSchemaOlder) || !regexp.MustCompile(`goes through v\d+\.\d+\.\d+ first`).MatchString(err.Error()) {
		t.Fatalf("err = %v, want ErrSchemaOlder and the release to go through", err)
	}
}
