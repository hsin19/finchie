package ingest

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/domain"
	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// fakeParser answers ParseDocument and DescribeParsers; the worker never calls the embedded (nil)
// OpenDocument.
type fakeParser struct {
	parserv2.ParserServiceClient
	response *parserv2.ParseDocumentResponse
	err      error
	requests []*parserv2.ParseDocumentRequest
	// What DescribeParsers says: the parser of response at its version, and this instance.
	instance string
}

func (f *fakeParser) DescribeParsers(context.Context, *parserv2.DescribeParsersRequest, ...grpc.CallOption) (*parserv2.DescribeParsersResponse, error) {
	described := &parserv2.DescribeParsersResponse{Instance: f.instance}
	if f.response != nil {
		described.Parsers = []*parserv2.ParserVersion{{Name: f.response.GetParser(), Version: f.response.GetParserVersion()}}
	}
	return described, nil
}

func (f *fakeParser) ParseDocument(_ context.Context, in *parserv2.ParseDocumentRequest, _ ...grpc.CallOption) (*parserv2.ParseDocumentResponse, error) {
	f.requests = append(f.requests, in)
	return f.response, f.err
}

func parsed(statement *parserv2.Statement, warnings ...string) *fakeParser {
	return &fakeParser{instance: "a", response: &parserv2.ParseDocumentResponse{
		Parser: "hsbc.credit_card", ParserVersion: "1", Statement: statement, Warnings: warnings,
	}}
}

// parsedAs is a parser of this name that returns the statement.
func parsedAs(parser string, statement *parserv2.Statement) *fakeParser {
	return &fakeParser{response: pt.Response(parser, statement)}
}

func failing(code codes.Code) *fakeParser {
	return &fakeParser{instance: "a", err: status.Error(code, "parser says no")}
}

func addDocument(t *testing.T, pool *pgxpool.Pool, name string) int64 {
	t.Helper()
	sum := sha256.Sum256([]byte(name))
	row, err := dbq.New(pool).UpsertDocument(t.Context(), dbq.UpsertDocumentParams{
		Sha256: sum[:], Filename: name, ContentType: "message/rfc822", Content: []byte("raw " + name),
	})
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func job(documentID int64, attempt int) *river.Job[ParseDocumentArgs] {
	return &river.Job[ParseDocumentArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 6},
		Args:   ParseDocumentArgs{DocumentID: documentID},
	}
}

// work runs the document's parse job, as attempt `attempt` of 6.
func work(t *testing.T, pool *pgxpool.Pool, parser parserv2.ParserServiceClient, id int64, attempt int) error {
	return NewWorker(pool, parser, time.Minute).Work(t.Context(), job(id, attempt))
}

// parse parses the document, which must succeed, and returns it.
func parse(t *testing.T, pool *pgxpool.Pool, id int64, parser parserv2.ParserServiceClient) int64 {
	t.Helper()
	if err := work(t, pool, parser, id, 1); err != nil {
		t.Fatal(err)
	}
	return id
}

// cancelled reports whether River will not run the job again.
func cancelled(err error) bool {
	var cancel *rivertype.JobCancelError
	return errors.As(err, &cancel)
}

func document(t *testing.T, pool *pgxpool.Pool, id int64) dbq.GetDocumentRow {
	t.Helper()
	row, err := dbq.New(pool).GetDocument(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// one runs a query of one row and one column.
func one[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// column runs a query of one column.
func column[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) []T {
	t.Helper()
	rows, err := pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[T])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func countRows(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	return one[int](t, pool, "SELECT count(*) FROM "+table)
}

func statementOf(t *testing.T, pool *pgxpool.Pool, documentID int64) int64 {
	t.Helper()
	return one[int64](t, pool, "SELECT id FROM statements WHERE document_id = $1", documentID)
}

func TestWorkerStoresAParsedStatement(t *testing.T) {
	pool := testdb.Pool(t)
	parser := parsed(sampleStatement(true), "minor OCR doubt")
	id := parse(t, pool, addDocument(t, pool, "october.eml"), parser)

	request := parser.requests[0]
	if request.GetDocumentId() != "1" || string(request.GetContent()) != "raw october.eml" {
		t.Fatalf("request = %v", request)
	}
	doc := document(t, pool, id)
	if doc.Status != domain.Parsed || *doc.Parser != "hsbc.credit_card" || doc.Warnings[0] != "minor OCR doubt" || !doc.ParsedAt.Valid {
		t.Fatalf("document = %+v", doc)
	}
	rows, err := dbq.New(pool).ListTransactions(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Description != "LEATHER SHOP FIRENZE" {
		t.Fatalf("transactions = %+v", rows)
	}
	if value, _ := rows[0].OriginalAmount.Value(); value != "780.00" {
		t.Fatalf("original amount = %v, want the exact decimal back", value)
	}
}

func TestABillsLinesAndWhatItOwesGoToItsBanksCardAccount(t *testing.T) {
	pool := testdb.Pool(t)
	parse(t, pool, addDocument(t, pool, "october.eml"), parsed(sampleStatement(true)))
	account := one[int64](t, pool, "SELECT id FROM accounts WHERE institution = 'hsbc' AND kind = 'credit_card' AND number = ''")
	if lines := one[int](t, pool, "SELECT count(*) FROM transactions t JOIN units u ON u.id = t.unit_id WHERE t.account_id = $1 AND u.symbol = 'TWD' AND u.kind = 'money'", account); lines != 2 {
		t.Fatalf("lines in the account = %d", lines)
	}

	november := sampleStatement(true)
	november.ClosingDate = &date.Date{Year: 2026, Month: 11, Day: 21}
	parse(t, pool, addDocument(t, pool, "november.eml"), parsed(november))
	other := sampleStatement(true)
	other.Institution = "taishin"
	parse(t, pool, addDocument(t, pool, "taishin.eml"), parsed(other))
	// One account per bank, a liability whose balance on each closing date is what that bill owes (ADR 0022).
	if countRows(t, pool, "accounts") != 2 || countRows(t, pool, "balances") != 3 {
		t.Fatalf("accounts = %d, balances = %d", countRows(t, pool, "accounts"), countRows(t, pool, "balances"))
	}
	if owed := one[string](t, pool, "SELECT amount::text FROM balances WHERE account_id = $1 ORDER BY as_of DESC LIMIT 1", account); owed != "-40010" {
		t.Fatalf("newest balance = %s, want the bill's total due as printed", owed)
	}
}

func TestWorkerFlagsAStatementThatDoesNotReconcile(t *testing.T) {
	pool := testdb.Pool(t)
	id := parse(t, pool, addDocument(t, pool, "unbalanced.eml"), parsed(sampleStatement(false)))
	if got := document(t, pool, id).Status; got != domain.NeedsReview {
		t.Fatalf("status = %s", got)
	}
	if countRows(t, pool, "statements") != 1 {
		t.Fatal("an unbalanced statement is still stored")
	}
}

func TestWorkerMarksASecondCopyOfAStatementAsDuplicate(t *testing.T) {
	pool := testdb.Pool(t)
	parser := parsed(sampleStatement(true))
	email := parse(t, pool, addDocument(t, pool, "statement.eml"), parser)
	pdf := parse(t, pool, addDocument(t, pool, "statement.pdf"), parser)
	if doc := document(t, pool, pdf); doc.Status != domain.Duplicate || doc.DuplicateOf == nil || *doc.DuplicateOf != email {
		t.Fatalf("second copy = %+v", doc)
	}
	if countRows(t, pool, "statements") != 1 || countRows(t, pool, "transactions") != 2 {
		t.Fatal("the duplicate must not add rows")
	}
}

func TestReparsingReplacesThePreviousResultAndKeepsTheAccount(t *testing.T) {
	pool := testdb.Pool(t)
	id := parse(t, pool, addDocument(t, pool, "again.eml"), parsed(sampleStatement(true)))
	before := statementOf(t, pool, id)

	fixed := sampleStatement(true)
	fixed.Accounts[0].Lines = fixed.Accounts[0].Lines[:1]
	parse(t, pool, id, parsed(fixed))
	if countRows(t, pool, "statements") != 1 || countRows(t, pool, "transactions") != 1 || countRows(t, pool, "accounts") != 1 {
		t.Fatal("re-parse must replace, not append")
	}
	// Its page and the links to it keep working.
	if after := statementOf(t, pool, id); after != before {
		t.Fatalf("statement id = %d after re-parse, want %d as before", after, before)
	}
	// A statement stored for the first time after that still gets an id of its own.
	next := sampleStatement(true)
	next.ClosingDate.Month++
	if got := statementOf(t, pool, parse(t, pool, addDocument(t, pool, "other.eml"), parsed(next))); got == before {
		t.Fatalf("a new statement took id %d", got)
	}
}

func TestADocumentThatCannotBeParsedFailsWithoutRetry(t *testing.T) {
	nan := sampleStatement(true)
	nan.Accounts[0].Lines[0].Amount.Value = "NaN"
	for name, c := range map[string]struct {
		parser  *fakeParser
		status  domain.DocumentStatus
		failure domain.Failure
		error   string
	}{
		"locked":                        {failing(codes.FailedPrecondition), domain.Failed, domain.Locked, "parser says no"},
		"no parser handles it: skipped": {failing(codes.Unimplemented), domain.Skipped, domain.Unsupported, "parser says no"},
		"a response with a NaN amount":  {parsed(nan), domain.Failed, domain.InvalidResponse, ""},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			id := addDocument(t, pool, "document.eml")
			if err := work(t, pool, c.parser, id, 1); !cancelled(err) {
				t.Fatalf("err = %v, want a cancelled job", err)
			}
			doc := document(t, pool, id)
			if doc.Status != c.status || doc.Failure == nil || *doc.Failure != c.failure || doc.Error == nil || (c.error != "" && *doc.Error != c.error) {
				t.Fatalf("document = %+v", doc)
			}
			if countRows(t, pool, "statements") != 0 {
				t.Fatal("a document that failed holds no statement")
			}
		})
	}
}

func TestErrorsThatMayPassRetryUntilAttemptsRunOut(t *testing.T) {
	rejected := sampleStatement(true)
	// Valid for the parser contract, but Postgres rejects it: currency is CHAR(3).
	rejected.CardBill.Currency = "TWDX"
	for name, c := range map[string]struct {
		parser  *fakeParser
		failure domain.Failure
	}{
		"the parser out of reach": {failing(codes.Unavailable), domain.Unavailable},
		"the result not stored":   {parsed(rejected), domain.OtherFailure},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			id := addDocument(t, pool, "later.eml")
			if err := work(t, pool, c.parser, id, 1); err == nil || cancelled(err) {
				t.Fatalf("first attempt: err = %v, want a plain error so River retries", err)
			}
			if got := document(t, pool, id).Status; got != domain.Pending {
				t.Fatalf("status after a retryable failure = %s", got)
			}
			if err := work(t, pool, c.parser, id, 6); !cancelled(err) {
				t.Fatalf("last attempt: err = %v, want a cancelled job", err)
			}
			// Failed for now, for Retry to take up again when the parser was out of reach: that says nothing of
			// the document.
			if doc := document(t, pool, id); doc.Status != domain.Failed || doc.Failure == nil || *doc.Failure != c.failure || doc.Error == nil || *doc.Error == "" {
				t.Fatalf("after the last attempt = %+v", doc)
			}
			if countRows(t, pool, "statements") != 0 {
				t.Fatal("a rejected statement must not be stored")
			}
		})
	}
}

// stoppingParser is a parse interrupted because the backend is stopping: River cancels the job's
// context mid-call, and the call fails with CANCELLED.
type stoppingParser struct {
	*fakeParser
	stop context.CancelFunc
}

func (p stoppingParser) ParseDocument(ctx context.Context, in *parserv2.ParseDocumentRequest, opts ...grpc.CallOption) (*parserv2.ParseDocumentResponse, error) {
	p.stop()
	return p.fakeParser.ParseDocument(ctx, in, opts...)
}

func TestAParseCancelledOnShutdownIsRetried(t *testing.T) {
	pool := testdb.Pool(t)
	id := addDocument(t, pool, "interrupted.eml")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	err := NewWorker(pool, stoppingParser{failing(codes.Canceled), stop}, time.Minute).Work(ctx, job(id, 1))
	if err == nil || cancelled(err) {
		t.Fatalf("err = %v, want a plain error so River retries", err)
	}
	if doc := document(t, pool, id); doc.Status != domain.Pending || doc.Error != nil {
		t.Fatalf("document = %+v, want it left pending for the next attempt", doc)
	}
}
