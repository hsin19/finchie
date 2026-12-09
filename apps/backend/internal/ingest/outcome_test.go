package ingest

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"
	"google.golang.org/grpc/codes"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/domain"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// Synthetic names and figures (ADR 0006).

func TestTwoAccountsStatementsForTheSameMonthAreTwoStatementsNotDuplicates(t *testing.T) {
	pool := testdb.Pool(t)
	second := monthly(10, 30, []held{{"範例航運", "500"}})
	second.Accounts[0].Number = "98**765"
	storeSecurities(t, pool, "first.eml", monthly(10, 30, []held{{"範例電子", "1000"}}))
	storeSecurities(t, pool, "second.eml", second)
	if n, duplicates := countRows(t, pool, "statements"), one[int](t, pool, "SELECT count(*) FROM documents WHERE status = 'duplicate'"); n != 2 || duplicates != 0 {
		t.Fatalf("statements = %d, %d document(s) taken for a duplicate; want one per account", n, duplicates)
	}

	// The same account's statement forwarded again still is one.
	storeSecurities(t, pool, "first-forwarded.eml", monthly(10, 30, []held{{"範例電子", "1000"}}))
	if n := countRows(t, pool, "statements"); n != 2 {
		t.Fatalf("statements = %d after a copy, want 2", n)
	}
}

func TestADocumentThatFailsWhenParsedAgainNoLongerHoldsItsStatement(t *testing.T) {
	pool := testdb.Pool(t)
	id := parse(t, pool, addDocument(t, pool, "statement.eml"), parsed(sampleStatement(true)))
	if countRows(t, pool, "statements") != 1 {
		t.Fatal("the first parse stored nothing")
	}

	// The parser no longer reads its layout: nothing it once read stays counted.
	_ = work(t, pool, failing(codes.Internal), id, 1)
	if doc := document(t, pool, id); doc.Status != domain.Failed || doc.Failure == nil || *doc.Failure != domain.Layout {
		t.Fatalf("document = %+v", doc)
	}
	if n := countRows(t, pool, "statements") + countRows(t, pool, "transactions"); n != 0 {
		t.Fatalf("%d rows left of a document that failed", n)
	}
}

// retried runs Retry twice, the second time before the jobs are worked, against a parser that describes
// itself as hsbc.credit_card version 1, instance "a", and returns how many parse jobs each document has.
func retried(t *testing.T, pool *pgxpool.Pool) map[int64]int {
	t.Helper()
	// Insert-only client: the jobs Retry queues are counted, not worked.
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := rivertest.WorkContext(t.Context(), client)
	for range 2 { // run again before the jobs are worked, it queues nothing more
		if err := NewRetryWorker(pool, parsed(sampleStatement(true))).Work(ctx, &river.Job[RetryArgs]{}); err != nil {
			t.Fatal(err)
		}
	}
	queued := map[int64]int{}
	for _, id := range column[int64](t, pool, "SELECT (args->>'document_id')::bigint FROM river_job WHERE kind = 'parse_document'") {
		queued[id]++
	}
	return queued
}

// finished adds a document that finished so.
func finished(t *testing.T, pool *pgxpool.Pool, name string, params dbq.FinishDocumentParams) int64 {
	t.Helper()
	params.ID = addDocument(t, pool, name)
	if params.Warnings == nil {
		params.Warnings = []string{}
	}
	if err := dbq.New(pool).FinishDocument(t.Context(), params); err != nil {
		t.Fatal(err)
	}
	return params.ID
}

func failed(failure domain.Failure, instance string) dbq.FinishDocumentParams {
	return dbq.FinishDocumentParams{Status: failure.Status(), Failure: &failure, Error: new(string), ParserInstance: &instance}
}

func parsedBy(name, version string) dbq.FinishDocumentParams {
	return dbq.FinishDocumentParams{Status: domain.Parsed, Parser: &name, ParserVersion: &version}
}

func TestRetryQueuesDocumentsThatStalledButNotOnesThatFailedForGood(t *testing.T) {
	pool := testdb.Pool(t)
	lost := addDocument(t, pool, "lost.eml") // pending, its job gone
	unreachable := finished(t, pool, "unreachable.eml", failed(domain.Unavailable, "a"))
	locked := finished(t, pool, "locked.eml", failed(domain.Locked, "a"))

	queued := retried(t, pool)
	if queued[lost] != 1 || queued[unreachable] != 1 || queued[locked] != 0 {
		t.Fatalf("parse jobs by document = %v; want lost %d and unreachable %d once, locked %d never", queued, lost, unreachable, locked)
	}
	if got := document(t, pool, unreachable).Status; got != domain.Pending {
		t.Fatalf("unreachable is %s, want pending again", got)
	}
}

func TestRetryQueuesWhatAnotherParserVersionReadOrAnEarlierInstanceFailed(t *testing.T) {
	pool := testdb.Pool(t)
	want := map[int64]int{
		finished(t, pool, "current.eml", parsedBy("hsbc.credit_card", "1")): 0,
		finished(t, pool, "older.eml", parsedBy("hsbc.credit_card", "0")):   1,
		// Its parser is no more.
		finished(t, pool, "gone.eml", parsedBy("retired.credit_card", "3")): 1,
		// A password may have been set since.
		finished(t, pool, "locked-before.eml", failed(domain.Locked, "an earlier instance")): 1,
		// A parser may have been added since.
		finished(t, pool, "skipped-before.eml", failed(domain.Unsupported, "an earlier instance")): 1,
		finished(t, pool, "skipped-now.eml", failed(domain.Unsupported, "a")):                      0,
	}
	queued := retried(t, pool)
	for id, want := range want {
		if queued[id] != want {
			t.Errorf("document %d: %d jobs, want %d", id, queued[id], want)
		}
	}
}
