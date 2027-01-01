// Package db owns the schema: goose migrations for Finchie's tables and River's own.
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrSchemaNewer means the database was migrated by a newer backend than this one.
var ErrSchemaNewer = errors.New("database schema is newer than this backend")

// ErrSchemaOlder means the migrations the database still needs were merged into the baseline.
var ErrSchemaOlder = errors.New("database schema is older than this backend can migrate")

// Connect opens the pool every query runs on. JIT is off: Postgres compiles a query it estimates costly,
// and the searches' and totals' estimates run high enough that compiling took longer than running them,
// tens of milliseconds a query on a ledger of a few thousand lines.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database URL: %w", err)
	}
	config.ConnConfig.RuntimeParams["jit"] = "off"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	return pool, nil
}

// Migrate brings the schema up to date. It runs at startup, so a new image never meets an old schema.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if err := MigrateTo(ctx, pool, goose.MaxVersion); err != nil {
		return err
	}

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("river migrations: %w", err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("apply river migrations: %w", err)
	}
	return nil
}

// SchemaVersion returns the highest goose migration version applied to pool.
func SchemaVersion(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return 0, fmt.Errorf("migrations: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }() // only wraps the pool, which the caller owns
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files)
	if err != nil {
		return 0, fmt.Errorf("migrations: %w", err)
	}
	current, _, err := provider.GetVersions(ctx)
	if err != nil {
		return 0, fmt.Errorf("schema version: %w", err)
	}
	return current, nil
}

// MigrateTo brings Finchie's schema up to a version, for restoring an older snapshot or testing what
// a migration does to the rows an older schema held.
func MigrateTo(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }() // only wraps the pool, which the caller owns
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	// An older image started on a newer schema would run its queries against tables it does not know,
	// and its migrations would do nothing: refuse to start instead (ADR 0005's originals stay; a newer
	// image, or restoring the database from before the upgrade, is the way back).
	current, newest, err := provider.GetVersions(ctx)
	if err != nil {
		return fmt.Errorf("schema version: %w", err)
	}
	if current > newest {
		return fmt.Errorf("%w: the database is at version %d, this backend knows up to %d", ErrSchemaNewer, current, newest)
	}
	if version != goose.MaxVersion && version > newest {
		return fmt.Errorf("%w: target version %d is newer than this backend's %d", ErrSchemaNewer, version, newest)
	}
	// The baseline builds the whole schema, so a database that ran only some of what it replaces cannot run it.
	// Its first line names the release that still has them.
	baseline := provider.ListSources()[0]
	if current > 0 && current < baseline.Version || version < baseline.Version {
		file, err := fs.ReadFile(files, baseline.Path)
		if err != nil {
			return fmt.Errorf("read the baseline: %w", err)
		}
		release, _, _ := strings.Cut(string(file), "\n")
		at := current
		if version < baseline.Version { // a snapshot's, to restore
			at = version
		}
		return fmt.Errorf("%w: it is at version %d, this backend starts at %d. %s",
			ErrSchemaOlder, at, baseline.Version, strings.TrimPrefix(release, "-- "))
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
