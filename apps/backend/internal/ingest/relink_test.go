package ingest

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	"github.com/hsin19/finchie/apps/backend/internal/ledger"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// refunded is November's bill, which refunds October's purchase (sampleStatement).
func refunded() *parserv2.Statement {
	november := sampleStatement(true)
	november.ClosingDate = pt.Day(11, 21)
	november.CardBill.DueDate = pt.Day(12, 8)
	november.Accounts[0].Lines = []*parserv2.Line{pt.CardLine(pt.Day(11, 2), "LEATHER SHOP FIRENZE",
		parserv2.LineKind_LINE_KIND_REFUND, "-28009", pt.Foreign("EUR", "-780.00"), pt.Country("IT"))}
	return november
}

func store(t *testing.T, pool *pgxpool.Pool, documentID int64, statement *parserv2.Statement) {
	t.Helper()
	if _, err := Store(t.Context(), pool, documentID, "", pt.Response("fake", statement)); err != nil {
		t.Fatal(err)
	}
}

func refundParent(t *testing.T, pool *pgxpool.Pool) *int64 {
	t.Helper()
	return one[*int64](t, pool, "SELECT parent_id FROM transactions WHERE kind = 'refund'")
}

func TestStoringAStatementRelinksTheWholeLedger(t *testing.T) {
	pool := testdb.Pool(t)
	purchaseID := func() int64 { return one[int64](t, pool, "SELECT id FROM transactions WHERE kind = 'purchase'") }

	store(t, pool, addDocument(t, pool, "november.eml"), refunded())
	if parent := refundParent(t, pool); parent != nil {
		t.Fatalf("refund linked to %d before its purchase was stored", *parent)
	}
	october := addDocument(t, pool, "october.eml")
	store(t, pool, october, sampleStatement(true))
	if parent, purchase := refundParent(t, pool), purchaseID(); parent == nil || *parent != purchase {
		t.Fatalf("refund parent = %v, want the purchase %d", parent, purchase)
	}

	// Parsing October again replaces the purchase with a new row.
	before := purchaseID()
	store(t, pool, october, sampleStatement(true))
	if parent, purchase := refundParent(t, pool), purchaseID(); purchase == before || parent == nil || *parent != purchase {
		t.Fatalf("after re-parse: refund parent = %v, want the new purchase %d (was %d)", parent, purchase, before)
	}
}

// A relink runs with every parse and at every start; one that finds the links as they are rewrites no row,
// and a line it no longer lists loses its link.
func TestARelinkWritesOnlyTheLinksThatChange(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	store(t, pool, addDocument(t, pool, "october.eml"), sampleStatement(true))
	store(t, pool, addDocument(t, pool, "november.eml"), refunded())
	if refundParent(t, pool) == nil {
		t.Fatal("refund not linked to its purchase")
	}

	// A row's xmin changes with every write of it.
	const versions = `SELECT (SELECT string_agg(xmin::text, ',' ORDER BY id) FROM transactions) || '|' ||
		(SELECT string_agg(xmin::text, ',' ORDER BY id) FROM statements)`
	before := one[string](t, pool, versions)
	if _, err := ledger.RelinkAll(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if after := one[string](t, pool, versions); after != before {
		t.Fatalf("a relink that changed no link rewrote rows: %s, then %s", before, after)
	}

	if err := dbq.New(pool).SetParents(ctx, dbq.SetParentsParams{}); err != nil {
		t.Fatal(err)
	}
	if parent := refundParent(t, pool); parent != nil {
		t.Fatalf("refund kept parent %d, which no link lists", *parent)
	}
}

// Two statements whose lines are linked, parsed again at the same time, over and over: neither may
// deadlock the other.
func TestConcurrentStoresDoNotDeadlock(t *testing.T) {
	pool := testdb.Pool(t)
	documents := map[int64]*parserv2.Statement{
		addDocument(t, pool, "october.eml"):  sampleStatement(true),
		addDocument(t, pool, "november.eml"): refunded(),
	}
	for id, statement := range documents {
		store(t, pool, id, statement)
	}
	for range 30 {
		errs := make(chan error, len(documents))
		for id, statement := range documents {
			go func() {
				_, err := Store(t.Context(), pool, id, "", pt.Response("fake", statement))
				errs <- err
			}()
		}
		for range documents {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	}
}
