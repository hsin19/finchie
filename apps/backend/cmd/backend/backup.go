package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hsin19/finchie/apps/backend/internal/backup"
	"github.com/hsin19/finchie/apps/backend/internal/db"
)

func runBackup(args []string) error {
	return onDatabase("backup", "out", "directory to write the snapshot into", "directory for content-addressed document originals", args,
		func(ctx context.Context, pool *pgxpool.Pool, snapshotDir, blobsDir string) (string, error) {
			res, err := backup.Backup(ctx, pool, snapshotDir, blobsDir)
			return fmt.Sprintf("backup complete: schema=%d tables=%d rows=%d blobs=%d new_blobs=%d repaired_blobs=%d",
				res.SchemaVersion, res.Tables, res.Rows, res.BlobsTotal, res.BlobsWritten, res.BlobsRepaired), err
		})
}

func runRestore(args []string) error {
	return onDatabase("restore", "in", "snapshot directory to restore from", "directory containing document originals", args,
		func(ctx context.Context, pool *pgxpool.Pool, snapshotDir, blobsDir string) (string, error) {
			res, err := backup.Restore(ctx, pool, snapshotDir, blobsDir)
			return fmt.Sprintf("restore complete: schema=%d tables=%d rows=%d blobs=%d",
				res.SchemaVersion, res.Tables, res.Rows, res.BlobsRestored), err
		})
}

// onDatabase reads a command's flags, connects, and prints what run reports once it succeeds.
func onDatabase(name, dirFlag, dirUsage, blobsUsage string, args []string,
	run func(ctx context.Context, pool *pgxpool.Pool, snapshotDir, blobsDir string) (string, error),
) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	snapshotDir := fs.String(dirFlag, "", dirUsage)
	blobsDir := fs.String("blobs", "", blobsUsage)
	databaseURL := fs.String("database-url", os.Getenv("BACKEND_DATABASE_URL"), "Postgres connection URL (default BACKEND_DATABASE_URL)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if *snapshotDir == "" || *blobsDir == "" {
		return fmt.Errorf("usage: backend %s --%s <snapshot-dir> --blobs <blobs-dir>", name, dirFlag)
	}
	if *databaseURL == "" {
		return errors.New("database URL is required (set BACKEND_DATABASE_URL or --database-url)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := db.Connect(ctx, *databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	summary, err := run(ctx, pool, *snapshotDir, *blobsDir)
	if err != nil {
		return err
	}
	fmt.Println(summary)
	return nil
}
