package ingest

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/genproto/googleapis/type/date"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	"github.com/hsin19/finchie/apps/backend/internal/ledger"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// Synthetic names and figures (ADR 0006).

type held struct{ name, shares string }

func holding(name, shares string) held { return held{name, shares} }

// traded is a trade of 2026, its shares as printed, positive: the line takes them off when sold.
func traded(month, day int32, name string, side parserv2.LineKind, shares, amount, net string) *parserv2.Line {
	if side == sell {
		shares = "-" + shares
	}
	return pt.Trade(pt.Day(month, day), name, side, shares, "10", amount, "20", "0", net)
}

// monthly is a statement for a month of 2026 whose holdings are as of the given day of the next month:
// its period ends with the month, and it closes on the holdings date (ADR 0026).
func monthly(month, holdingsDay int32, holdings []held, trades ...*parserv2.Line) *parserv2.Statement {
	s := securities(pt.Day(month, 1), pt.Day(month+1, holdingsDay), holdings, trades...)
	end := time.Date(2026, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC)
	s.PeriodEnd = pt.Day(month, int32(end.Day())) //nolint:gosec // a day of the month
	return s
}

// daily is a daily trade report of 2026: that day's trades, and the holdings at its end (ADR 0026).
func daily(month, day int32, holdings []held, trades ...*parserv2.Line) *parserv2.Statement {
	return securities(pt.Day(month, day), pt.Day(month, day), holdings, trades...)
}

func securities(start, closing *date.Date, holdings []held, trades ...*parserv2.Line) *parserv2.Statement {
	balances := make([]*parserv2.Balance, 0, len(holdings))
	for _, h := range holdings {
		balances = append(balances, pt.Balance(h.name, closing, h.shares))
	}
	s := pt.Securities("skis", "12**345", start, closing, balances, trades...)
	s.Checks = []*parserv2.Check{pt.Check("應收付金額", "TWD", "0", "0")}
	return s
}

func storeSecurities(t *testing.T, pool *pgxpool.Pool, name string, statement *parserv2.Statement) {
	t.Helper()
	id := addDocument(t, pool, name)
	parser := &fakeParser{response: pt.Response("skis.securities", statement)}
	if err := NewWorker(pool, parser, time.Minute).Work(t.Context(), job(id, 1, 6)); err != nil {
		t.Fatal(err)
	}
}

func securitiesAccount(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(t.Context(), "SELECT id FROM accounts WHERE kind = 'securities'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// strings of each balance of the account, "unit as_of amount", in order.
func holdingsOf(t *testing.T, pool *pgxpool.Pool, account int64) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT u.symbol || ' ' || to_char(b.as_of, 'MM-DD') || ' ' || b.amount::text
		 FROM balances b JOIN units u ON u.id = b.unit_id
		 WHERE b.account_id = $1 AND u.kind = 'security' ORDER BY b.as_of, u.symbol`, account)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	return got
}

var (
	buy  = parserv2.LineKind_LINE_KIND_BUY
	sell = parserv2.LineKind_LINE_KIND_SELL
)

func TestASecuritiesStatementStoresTradesAsSharesAndHoldingsAsBalances(t *testing.T) {
	pool := testdb.Pool(t)
	storeSecurities(t, pool, "july.eml", monthly(7, 4,
		[]held{holding("範例一號", "1000"), holding("範例電子", "3500")},
		traded(7, 3, "範例電子", sell, "2000", "101000", "100554"),
		traded(7, 10, "範例一號", buy, "1000", "20000", "-20020"),
	))
	account := securitiesAccount(t, pool)

	rows, err := pool.Query(t.Context(), `
		SELECT u.symbol, t.kind, t.amount::text, tr.amount::text, tr.net::text
		FROM transactions t JOIN trades tr ON tr.transaction_id = t.id JOIN units u ON u.id = t.unit_id
		WHERE t.account_id = $1 ORDER BY t.line_no`, account)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for rows.Next() {
		var unit, kind, shares, amount, net string
		if err := rows.Scan(&unit, &kind, &shares, &amount, &net); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s %s %s", unit, kind, shares, amount, net))
	}
	// Shares sold leave the account; the money stays as the statement prints it.
	want := []string{"範例電子 sell -2000 101000 100554", "範例一號 buy 1000 20000 -20020"}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Fatalf("lines = %v, want %v", lines, want)
	}
	if got := holdingsOf(t, pool, account); fmt.Sprint(got) != fmt.Sprint([]string{"範例一號 08-04 1000", "範例電子 08-04 3500"}) {
		t.Fatalf("holdings = %v", got)
	}
}

func TestASecurityAStatementDoesNotListIsAtZeroWhicheverStatementArrivesFirst(t *testing.T) {
	pool := testdb.Pool(t)
	june := monthly(6, 2, []held{holding("範例電子", "5500"), holding("範例航運", "1000")})
	july := monthly(7, 4, []held{holding("範例一號", "1000"), holding("範例電子", "3500")},
		traded(7, 3, "範例電子", sell, "2000", "101000", "100554"),
		traded(7, 10, "範例一號", buy, "1000", "20000", "-20020"),
		traded(7, 15, "範例航運", sell, "1000", "30000", "29900"),
	)
	storeSecurities(t, pool, "july.eml", july)
	storeSecurities(t, pool, "june.eml", june)
	account := securitiesAccount(t, pool)

	want := []string{
		"範例一號 07-02 0", "範例航運 07-02 1000", "範例電子 07-02 5500",
		"範例一號 08-04 1000", "範例航運 08-04 0", "範例電子 08-04 3500",
	}
	if got := holdingsOf(t, pool, account); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("holdings = %v, want %v", got, want)
	}
	// Every change has its trade.
	if gaps, err := ledger.Gaps(t.Context(), dbq.New(pool), &account); err != nil || len(gaps) != 0 {
		t.Fatalf("gaps = %+v (%v)", gaps, err)
	}
}

func TestSharesNoTradeExplainsAreAGap(t *testing.T) {
	pool := testdb.Pool(t)
	storeSecurities(t, pool, "june.eml", monthly(6, 2, []held{holding("範例電子", "5500")}))
	// A stock dividend of 100 shares: no trade says so.
	storeSecurities(t, pool, "july.eml", monthly(7, 4, []held{holding("範例電子", "3600")},
		traded(7, 3, "範例電子", sell, "2000", "101000", "100554"),
	))
	account := securitiesAccount(t, pool)
	gaps, err := ledger.Gaps(t.Context(), dbq.New(pool), &account)
	if err != nil || len(gaps) == 0 {
		t.Fatalf("gaps = %+v (%v), want one", gaps, err)
	}
	if len(gaps) != 1 || gaps[0].Unit != "範例電子" || gaps[0].Unseen.RatString() != "100" {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// linesOf are the account's lines, "document day unit shares", in order.
func linesOf(t *testing.T, pool *pgxpool.Pool, account int64) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT d.filename || ' ' || to_char(t.transaction_date, 'MM-DD') || ' ' || u.symbol || ' ' || t.amount::text
		 FROM transactions t JOIN units u ON u.id = t.unit_id
		 JOIN statements s ON s.id = t.statement_id JOIN documents d ON d.id = s.document_id
		 WHERE t.account_id = $1 ORDER BY t.transaction_date, u.symbol`, account)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	return got
}

// June's statement, then July's trades in daily reports and July's statement, which counts in its
// holdings trades of August 3 that only that day's report lists: one sells out a security July never
// traded, so July's statement lists nothing of it. Its last report is of July 31, the day its period ends.
// Synthetic figures (ADR 0006).
func juneStatement() *parserv2.Statement {
	return monthly(6, 2, []held{holding("範例鋼鐵", "2000"), holding("範例電子", "5500")})
}

func julyReports() map[string]*parserv2.Statement {
	return map[string]*parserv2.Statement{
		"0703.eml": daily(7, 3, []held{holding("範例鋼鐵", "2000"), holding("範例電子", "3500")},
			traded(7, 3, "範例電子", sell, "2000", "101000", "100554")),
		"0710.eml": daily(7, 10, []held{holding("範例一號", "1000"), holding("範例鋼鐵", "2000"), holding("範例電子", "3500")},
			traded(7, 10, "範例一號", buy, "1000", "20000", "-20020")),
		"0731.eml": daily(7, 31, []held{holding("範例一號", "1500"), holding("範例鋼鐵", "2000"), holding("範例電子", "3500")},
			traded(7, 31, "範例一號", buy, "500", "10000", "-10020")),
		"0803.eml": daily(8, 3, []held{holding("範例一號", "1500"), holding("範例航運", "1000"), holding("範例電子", "3500")},
			traded(8, 3, "範例航運", buy, "1000", "30000", "-30030"),
			traded(8, 3, "範例鋼鐵", sell, "2000", "40000", "39860")),
	}
}

func julyStatement() *parserv2.Statement {
	return monthly(7, 4, []held{holding("範例一號", "1500"), holding("範例航運", "1000"), holding("範例電子", "3500")},
		traded(7, 3, "範例電子", sell, "2000", "101000", "100554"),
		traded(7, 10, "範例一號", buy, "1000", "20000", "-20020"),
		traded(7, 31, "範例一號", buy, "500", "10000", "-10020"),
	)
}

func storeReports(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, name := range []string{"0703.eml", "0710.eml", "0731.eml", "0803.eml"} {
		storeSecurities(t, pool, name, julyReports()[name])
	}
}

func checkNoGaps(t *testing.T, pool *pgxpool.Pool, account int64) {
	t.Helper()
	if gaps, err := ledger.Gaps(t.Context(), dbq.New(pool), &account); err != nil || len(gaps) != 0 {
		t.Fatalf("gaps = %+v (%v)", gaps, err)
	}
}

func TestDailyReportsAloneJoinUpWithTheStatementBefore(t *testing.T) {
	pool := testdb.Pool(t)
	storeSecurities(t, pool, "june.eml", juneStatement())
	storeReports(t, pool)
	account := securitiesAccount(t, pool)

	want := []string{
		"0703.eml 07-03 範例電子 -2000", "0710.eml 07-10 範例一號 1000", "0731.eml 07-31 範例一號 500",
		"0803.eml 08-03 範例航運 1000", "0803.eml 08-03 範例鋼鐵 -2000",
	}
	if got := linesOf(t, pool, account); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("lines = %v, want %v", got, want)
	}
	checkNoGaps(t, pool, account)
}

func TestAMonthlyStatementStandsOverItsMonthsDailyReportsWhicheverArrivesFirst(t *testing.T) {
	// Its trades and holdings stand over every security of July's reports, even one it lists nothing of,
	// and over the report of July 31, the day its period ends too. August's report, whose trades its
	// holdings count, stands beside it.
	wantLines := []string{
		"july.eml 07-03 範例電子 -2000", "july.eml 07-10 範例一號 1000", "july.eml 07-31 範例一號 500",
		"0803.eml 08-03 範例航運 1000", "0803.eml 08-03 範例鋼鐵 -2000",
	}
	wantHoldings := []string{
		"範例一號 07-02 0", "範例航運 07-02 0", "範例鋼鐵 07-02 2000", "範例電子 07-02 5500",
		"範例一號 08-03 1500", "範例航運 08-03 1000", "範例鋼鐵 08-03 0", "範例電子 08-03 3500",
		"範例一號 08-04 1500", "範例航運 08-04 1000", "範例鋼鐵 08-04 0", "範例電子 08-04 3500",
	}
	for name, store := range map[string]func(*testing.T, *pgxpool.Pool){
		"reports first": func(t *testing.T, pool *pgxpool.Pool) {
			storeReports(t, pool)
			storeSecurities(t, pool, "july.eml", julyStatement())
		},
		"statement first": func(t *testing.T, pool *pgxpool.Pool) {
			storeSecurities(t, pool, "july.eml", julyStatement())
			storeReports(t, pool)
		},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			storeSecurities(t, pool, "june.eml", juneStatement())
			store(t, pool)
			account := securitiesAccount(t, pool)
			if got := linesOf(t, pool, account); fmt.Sprint(got) != fmt.Sprint(wantLines) {
				t.Fatalf("lines = %v, want %v", got, wantLines)
			}
			if got := holdingsOf(t, pool, account); fmt.Sprint(got) != fmt.Sprint(wantHoldings) {
				t.Fatalf("holdings = %v, want %v", got, wantHoldings)
			}
			checkNoGaps(t, pool, account)
			// A trade a report stood over keeps its money once, the statement's.
			var trades int
			if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM trades").Scan(&trades); err != nil || trades != 5 {
				t.Fatalf("trades = %d (%v), want 5", trades, err)
			}
		})
	}
}
