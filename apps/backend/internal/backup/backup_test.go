package backup_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hsin19/finchie/apps/backend/internal/backup"
	"github.com/hsin19/finchie/apps/backend/internal/db"
	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// migrated is a database of the test's own at the newest schema, or at version when one is given, holding
// a pending document of each body, named doc-0.eml, doc-1.eml, ….
func migrated(t *testing.T, version int64, bodies ...string) *pgxpool.Pool {
	t.Helper()
	pool := testdb.Empty(t)
	var err error
	if version > 0 {
		err = db.MigrateTo(t.Context(), pool, version)
	} else {
		err = db.Migrate(t.Context(), pool)
	}
	if err != nil {
		t.Fatal(err)
	}
	for i, body := range bodies {
		sum := sha256.Sum256([]byte(body))
		if _, err := pool.Exec(t.Context(), `INSERT INTO documents (sha256, filename, content_type, content, status)
			VALUES ($1, $2, 'message/rfc822', $3, 'pending')`, sum[:], fmt.Sprintf("doc-%d.eml", i), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// backUp takes a snapshot of pool into a new directory, its blobs into blobs.
func backUp(t *testing.T, pool *pgxpool.Pool, blobs string) (string, backup.BackupResult) {
	t.Helper()
	snap := filepath.Join(t.TempDir(), "snap")
	res, err := backup.Backup(t.Context(), pool, snap, blobs)
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	return snap, res
}

func blobName(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func TestBackupAndRestoreRoundTrip(t *testing.T) {
	src := migrated(t, 0)
	ctx := t.Context()
	pdf1 := []byte("%PDF-1.7 synthetic bill bytes one\x00\xff\xfe")
	pdf2 := []byte("%PDF-1.7 synthetic bill bytes two (duplicate)")
	sum1, sum2 := sha256.Sum256(pdf1), sha256.Sum256(pdf2)

	// Populate linked tables including self-referencing documents.duplicate_of and mutually
	// self-referencing transactions.counterpart_id. Synthetic figures (ADR 0006).
	if _, err := src.Exec(ctx, `
		INSERT INTO documents (sha256, filename, content_type, content, status, parser, parser_version, warnings)
		VALUES
			($1, 'bill-1.eml', 'message/rfc822', $2, 'parsed', 'esun', '1.0.0', ARRAY['minor note']),
			($3, 'bill-2.eml', 'message/rfc822', $4, 'duplicate', 'esun', '1.0.0', '{}')`,
		sum1[:], pdf1, sum2[:], pdf2); err != nil {
		t.Fatalf("seed documents: %v", err)
	}
	if _, err := src.Exec(ctx, `
		UPDATE documents SET duplicate_of = (SELECT id FROM documents WHERE filename = 'bill-1.eml')
		WHERE filename = 'bill-2.eml';

		INSERT INTO accounts (institution, kind, number, name)
		VALUES
			('esun', 'credit_card', '', 'Main Card'),
			('taishin', 'deposit', '12**345', 'Main Deposit');

		INSERT INTO statements (document_id, institution, kind, account_numbers, period_start, closing_date, due_date, currency, total_due, balanced)
		VALUES
			((SELECT id FROM documents WHERE filename = 'bill-1.eml'), 'esun', 'credit_card', '', '2026-10-01', '2026-10-21', '2026-11-08', 'TWD', 1500, true);

		INSERT INTO statement_checks (statement_id, position, name, unit, computed, stated, balanced)
		VALUES
			((SELECT id FROM statements LIMIT 1), 0, 'New charges', 'TWD', 1500, 1500, true);

		INSERT INTO balances (account_id, unit_id, as_of, amount, statement_id)
		VALUES
			((SELECT id FROM accounts WHERE kind = 'credit_card'), (SELECT id FROM units WHERE symbol = 'TWD'), '2026-10-21', 1500, (SELECT id FROM statements LIMIT 1)),
			((SELECT id FROM accounts WHERE kind = 'deposit'), (SELECT id FROM units WHERE symbol = 'TWD'), '2026-10-21', 50000, NULL);

		INSERT INTO transactions (statement_id, account_id, unit_id, line_no, transaction_date, kind, description, amount, memo, external_id)
		VALUES
			((SELECT id FROM statements LIMIT 1), (SELECT id FROM accounts WHERE kind = 'credit_card'), (SELECT id FROM units WHERE symbol = 'TWD'), 0, '2026-10-10', 'purchase', 'Coffee shop', 1500, '', NULL),
			((SELECT id FROM statements LIMIT 1), (SELECT id FROM accounts WHERE kind = 'credit_card'), (SELECT id FROM units WHERE symbol = 'TWD'), 1, '2026-10-11', 'foreign_transaction_fee', 'Foreign fee', 20, '', NULL),
			(NULL, (SELECT id FROM accounts WHERE kind = 'deposit'), (SELECT id FROM units WHERE symbol = 'TWD'), 0, '2026-10-25', 'payment', 'Pay card', -1500, 'autopay', 'ext-1');

		UPDATE transactions SET parent_id = (SELECT id FROM transactions WHERE description = 'Coffee shop')
		WHERE description = 'Foreign fee';
		UPDATE transactions SET counterpart_id = (SELECT id FROM transactions WHERE description = 'Pay card')
		WHERE description = 'Coffee shop';
		UPDATE transactions SET counterpart_id = (SELECT id FROM transactions WHERE description = 'Coffee shop')
		WHERE description = 'Pay card';
		UPDATE statements SET paid_by = (SELECT id FROM transactions WHERE description = 'Pay card');

		INSERT INTO payees (counterparty, name) VALUES ('RAW SHOP', 'Nice Shop');
		INSERT INTO push_keys (public_key, private_key) VALUES ('pub', 'priv');
		INSERT INTO push_subscriptions (endpoint, p256dh, auth) VALUES ('https://push.example/1', 'k1', 'a1');`); err != nil {
		t.Fatalf("seed source db: %v", err)
	}

	blobs := filepath.Join(t.TempDir(), "blobs")
	snap, res1 := backUp(t, src, blobs)
	if res1.BlobsTotal != 2 || res1.BlobsWritten != 2 {
		t.Fatalf("first backup blobs = total %d written %d, want 2/2", res1.BlobsTotal, res1.BlobsWritten)
	}
	if bytes.Contains(readGzipFile(t, snap, "tables/documents.copy.gz"), []byte("synthetic bill bytes")) {
		t.Fatal("documents.copy.gz unexpectedly contains document content")
	}
	if lines := strings.Fields(string(readTestFile(t, snap, "blobs.sha256"))); len(lines) != 2 {
		t.Fatalf("blobs.sha256 lines = %q, want 2", lines)
	}
	for _, pdf := range [][]byte{pdf1, pdf2} {
		if got := readTestFile(t, blobs, blobName(string(pdf))); !bytes.Equal(got, pdf) {
			t.Fatalf("blob bytes mismatch")
		}
	}
	// A second snapshot sharing blobs reuses existing blobs without extracting them again.
	if _, res2 := backUp(t, src, blobs); res2.BlobsTotal != 2 || res2.BlobsWritten != 0 {
		t.Fatalf("second backup blobs = total %d written %d, want 2/0", res2.BlobsTotal, res2.BlobsWritten)
	}

	dst := testdb.Empty(t)
	restored, err := backup.Restore(ctx, dst, snap, blobs)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.SchemaVersion != res1.SchemaVersion || restored.Rows != res1.Rows || restored.BlobsRestored != 2 {
		t.Fatalf("restore result = %+v, want schema %d rows %d blobs 2", restored, res1.SchemaVersion, res1.Rows)
	}
	// Contents, duplicate_of, and the circular counterpart_id links survived.
	var gotPDF1, gotPDF2 []byte
	var dupOf, linked int64
	if err := dst.QueryRow(ctx, `
		SELECT (SELECT content FROM documents WHERE filename = 'bill-1.eml'),
		       (SELECT content FROM documents WHERE filename = 'bill-2.eml'),
		       (SELECT duplicate_of FROM documents WHERE filename = 'bill-2.eml'),
		       (SELECT count(*) FROM transactions WHERE counterpart_id IS NOT NULL)`).Scan(&gotPDF1, &gotPDF2, &dupOf, &linked); err != nil {
		t.Fatalf("query restored rows: %v", err)
	}
	if !bytes.Equal(gotPDF1, pdf1) || !bytes.Equal(gotPDF2, pdf2) || dupOf == 0 || linked != 2 {
		t.Fatalf("restored: content matches %v, duplicate_of %d, linked transactions %d",
			bytes.Equal(gotPDF1, pdf1) && bytes.Equal(gotPDF2, pdf2), dupOf, linked)
	}
	// Identity sequences were synced so new inserts do not collide with restored ids.
	pdf3 := []byte("brand new statement after restore")
	sum3 := sha256.Sum256(pdf3)
	var newDocID int64
	if err := dst.QueryRow(ctx, `
		INSERT INTO documents (sha256, filename, content_type, content, status)
		VALUES ($1, 'bill-3.eml', 'message/rfc822', $2, 'pending')
		RETURNING id`, sum3[:], pdf3).Scan(&newDocID); err != nil {
		t.Fatalf("insert after restore failed (sequence out of sync?): %v", err)
	}
	if newDocID <= 2 {
		t.Fatalf("new document id = %d, want > 2", newDocID)
	}
	// Normal startup Migrate (goose + River) succeeds on the restored database.
	if err := db.Migrate(ctx, dst); err != nil {
		t.Fatalf("post-restore Migrate: %v", err)
	}
}

func TestRestoreOlderSchemaMigratesForward(t *testing.T) {
	// The oldest schema there is: the baseline's, which is also the newest until a migration follows it.
	files, err := os.ReadDir("../db/migrations")
	if err != nil {
		t.Fatal(err)
	}
	number, _, _ := strings.Cut(files[0].Name(), "_")
	oldest, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	snap, blobs := backUpOne(t, migrated(t, oldest, "older schema document"))
	dst := testdb.Empty(t)
	res, err := backup.Restore(t.Context(), dst, snap, blobs)
	if err != nil {
		t.Fatalf("restore at version %d: %v", oldest, err)
	}
	current, err := db.SchemaVersion(t.Context(), dst)
	if err != nil || res.SchemaVersion != oldest || current != oldest {
		t.Fatalf("restored schema version = %d, database at %d (%v), want %d", res.SchemaVersion, current, err, oldest)
	}
	if err := db.Migrate(t.Context(), dst); err != nil {
		t.Fatalf("migrate restored version %d forward: %v", oldest, err)
	}
}

func TestBackupAndRestoreRefuseWhatTheyCannotTrust(t *testing.T) {
	body := "real document content"
	src := migrated(t, 0, body)
	snap, blobs := backUpOne(t, src)
	blob, ctx := filepath.Join(blobs, blobName(body)), t.Context()
	if _, err := backup.Backup(ctx, src, snap, blobs); !errors.Is(err, backup.ErrSnapshotExists) {
		t.Fatalf("duplicate backup err = %v, want ErrSnapshotExists", err)
	}
	if _, err := backup.Restore(ctx, src, snap, blobs); !errors.Is(err, backup.ErrDatabaseNotEmpty) {
		t.Fatalf("non-empty restore err = %v, want ErrDatabaseNotEmpty", err)
	}

	// A blob corrupt or missing is refused before the target database is touched.
	dst := testdb.Empty(t)
	if err := os.WriteFile(blob, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Restore(ctx, dst, snap, blobs); !errors.Is(err, backup.ErrBlobCorrupt) {
		t.Fatalf("corrupt blob err = %v, want ErrBlobCorrupt", err)
	}
	if err := os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Restore(ctx, dst, snap, blobs); !errors.Is(err, backup.ErrBlobMissing) {
		t.Fatalf("missing blob err = %v, want ErrBlobMissing", err)
	}
	var hasGoose bool
	if err := dst.QueryRow(ctx, "SELECT to_regclass('public.goose_db_version') IS NOT NULL").Scan(&hasGoose); err != nil || hasGoose {
		t.Fatalf("target database touched despite invalid blobs: %v (%v)", hasGoose, err)
	}

	// A blob cut short, as a crash between rename and the data reaching disk could leave it without the
	// syncs, is written again by the next backup.
	if err := os.WriteFile(blob, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, res := backUp(t, src, blobs); res.BlobsWritten != 0 || res.BlobsRepaired != 1 {
		t.Fatalf("second backup blobs = written %d repaired %d, want 0/1", res.BlobsWritten, res.BlobsRepaired)
	}
	if got := readTestFile(t, blobs, blobName(body)); string(got) != body {
		t.Fatalf("blob after repair = %q, want the original", got)
	}

	// A snapshot of a schema newer than the backend's.
	editManifest(t, snap, func(m *backup.Manifest) { m.SchemaVersion = 99999 })
	if _, err := backup.Restore(ctx, testdb.Empty(t), snap, blobs); !errors.Is(err, db.ErrSchemaNewer) {
		t.Fatalf("newer schema err = %v, want ErrSchemaNewer", err)
	}

	// One of a schema from before the baseline.
	editManifest(t, snap, func(m *backup.Manifest) { m.SchemaVersion = 1 })
	if _, err := backup.Restore(ctx, testdb.Empty(t), snap, blobs); !errors.Is(err, db.ErrSchemaOlder) {
		t.Fatalf("older schema err = %v, want ErrSchemaOlder", err)
	}
}

func TestRestoreFailedMidwayCanBeRetriedOnTheSameDatabase(t *testing.T) {
	body := "document restored on the second try"
	snap, blobs := backUpOne(t, migrated(t, 0, body))
	// A row count that disagrees with the dump fails the restore after it has migrated the database.
	good := editManifest(t, snap, func(m *backup.Manifest) {
		for i := range m.Tables {
			if m.Tables[i].Name == "documents" {
				m.Tables[i].Rows++
			}
		}
	})
	dst := testdb.Empty(t)
	ctx := t.Context()
	if _, err := backup.Restore(ctx, dst, snap, blobs); err == nil || errors.Is(err, backup.ErrDatabaseNotEmpty) {
		t.Fatalf("restore with a wrong row count err = %v, want a load failure", err)
	}
	if pending, err := dbq.New(dst).HasRestorePending(ctx); err != nil || !pending {
		t.Fatalf("marker after a failed restore = %v (err %v), want one", pending, err)
	}
	if _, err := backup.Backup(ctx, dst, filepath.Join(t.TempDir(), "snap-of-half"), blobs); !errors.Is(err, backup.ErrRestorePending) {
		t.Fatalf("backup of a half-restored database err = %v, want ErrRestorePending", err)
	}

	writeManifest(t, snap, good)
	if _, err := backup.Restore(ctx, dst, snap, blobs); err != nil {
		t.Fatalf("retry restore: %v", err)
	}
	if pending, err := dbq.New(dst).HasRestorePending(ctx); err != nil || pending {
		t.Fatalf("marker after a finished restore = %v (err %v), want gone", pending, err)
	}
	var got []byte
	if err := dst.QueryRow(ctx, "SELECT content FROM documents WHERE filename = 'doc-0.eml'").Scan(&got); err != nil || string(got) != body {
		t.Fatalf("restored content = %q (%v), want the original", got, err)
	}
	// Finished, the database is in use again: a further restore is refused.
	if _, err := backup.Restore(ctx, dst, snap, blobs); !errors.Is(err, backup.ErrDatabaseNotEmpty) {
		t.Fatalf("restore over a restored database err = %v, want ErrDatabaseNotEmpty", err)
	}
}

// backUpOne takes a snapshot of pool with a blob directory of its own.
func backUpOne(t *testing.T, pool *pgxpool.Pool) (snap, blobs string) {
	t.Helper()
	blobs = filepath.Join(t.TempDir(), "blobs")
	snap, _ = backUp(t, pool, blobs)
	return snap, blobs
}

// editManifest changes the snapshot's manifest, and returns it as it was.
func editManifest(t *testing.T, snap string, edit func(*backup.Manifest)) []byte {
	t.Helper()
	good := readTestFile(t, snap, "manifest.json")
	var m backup.Manifest
	if err := json.Unmarshal(good, &m); err != nil {
		t.Fatal(err)
	}
	edit(&m)
	edited, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	writeManifest(t, snap, edited)
	return good
}

func writeManifest(t *testing.T, snap string, manifest []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(snap, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readGzipFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(readTestFile(t, dir, name)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
