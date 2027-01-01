package quotes

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// The lists' shapes; names, codes, and prices are made up (ADR 0006).
const (
	twse = `[{"Date":"1151106","Code":"1234","Name":"範例電子","ClosingPrice":"50.50"},
	         {"Date":"1151106","Code":"9999","Name":"沒人持有","ClosingPrice":"10.00"},
	         {"Date":"1151106","Code":"00999A","Name":"範例⼀號","ClosingPrice":"8.00"}]`
	tpex = `[{"Date":"1151106","SecuritiesCompanyCode":"5678","CompanyName":"範例航運","Close":"25.05 "},
	         {"Date":"1151106","SecuritiesCompanyCode":"5679","CompanyName":"範例停牌","Close":"--"}]`
)

// serve answers with body, or with 503 when there is none.
func serve(t *testing.T, body string) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if body == "" {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// held is a database where an account holds these securities, as a stored statement would have it.
func held(t *testing.T, names ...string) *pgxpool.Pool {
	t.Helper()
	pool := testdb.Pool(t)
	queries, ctx := dbq.New(pool), t.Context()
	doc, err := queries.UpsertDocument(ctx, dbq.UpsertDocumentParams{Sha256: []byte("x"), Filename: "x.eml", ContentType: "message/rfc822", Content: []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	day := pgtype.Date{Time: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), Valid: true}
	statement, err := queries.InsertStatement(ctx, dbq.InsertStatementParams{DocumentID: doc.ID, Institution: "skis", Kind: "securities", ClosingDate: day, Balanced: true})
	if err != nil {
		t.Fatal(err)
	}
	account, err := queries.UpsertAccount(ctx, dbq.UpsertAccountParams{Institution: "skis", Kind: "securities", Number: "12**345"})
	if err != nil {
		t.Fatal(err)
	}
	units, err := queries.EnsureUnits(ctx, dbq.EnsureUnitsParams{Kind: "security", Symbols: names})
	if err != nil {
		t.Fatal(err)
	}
	var shares pgtype.Numeric
	_ = shares.Scan("1000")
	for _, unit := range units {
		if err := queries.InsertBalance(ctx, dbq.InsertBalanceParams{AccountID: account, UnitID: unit.ID, AsOf: day, Amount: shares, StatementID: statement}); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func work(t *testing.T, pool *pgxpool.Pool, feeds ...Feed) ([]string, error) {
	t.Helper()
	err := NewWorker(pool, http.DefaultClient, feeds).Work(t.Context(), &river.Job[FetchArgs]{})
	return testdb.Lines(t, pool, `
		SELECT to_char(p.as_of AT TIME ZONE 'Asia/Taipei', 'YYYY-MM-DD HH24:MI') || ' ' || u.symbol || ' ' || u.code || ' ' || u.market
		       || ' ' || p.source || ': ' || p.amount::text || ' = ' || p.quote_amount::text || ' ' || q.symbol
		FROM prices p JOIN units u ON u.id = p.unit_id JOIN units q ON q.id = p.quote_unit_id
		WHERE u.kind = 'security'
		ORDER BY u.symbol`), err
}

func TestTheClosesOfHeldSecuritiesAreKeptByNameFromBothExchanges(t *testing.T) {
	pool := held(t, "範例電子", "範例一號", "範例航運", "範例停牌")
	feeds := []Feed{{Market: "twse", URL: serve(t, twse)}, {Market: "tpex", URL: serve(t, tpex)}}
	for range 2 { // a second run the same day replaces, not duplicates
		got, err := work(t, pool, feeds...)
		// Names as statements spell them (`一`, not `⼀`), closes as printed, as of the close; nothing for a
		// name no one holds, nor for one that did not trade.
		want := []string{
			"2026-11-06 13:30 範例一號 00999A twse twse: 1 = 8.00 TWD",
			"2026-11-06 13:30 範例航運 5678 tpex tpex: 1 = 25.05 TWD",
			"2026-11-06 13:30 範例電子 1234 twse twse: 1 = 50.50 TWD",
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("quotes = %v (%v), want %v", got, err, want)
		}
	}
}

func TestOneExchangeDownKeepsTheOthersClosesAndFailsForARetry(t *testing.T) {
	got, err := work(t, held(t, "範例電子"), Feed{Market: "tpex", URL: serve(t, "")}, Feed{Market: "twse", URL: serve(t, twse)})
	if err == nil || len(got) != 1 {
		t.Fatalf("quotes = %v (%v), want the listed one and an error for River to retry", got, err)
	}
}

func TestNothingHeldAsksNothing(t *testing.T) {
	asked := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer server.Close()
	if _, err := work(t, testdb.Pool(t), Feed{Market: "twse", URL: server.URL}); err != nil || asked {
		t.Fatalf("err = %v, asked = %v", err, asked)
	}
}
