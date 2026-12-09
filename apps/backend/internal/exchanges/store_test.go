package exchanges

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

func held(pairs ...string) map[string]*big.Rat {
	holdings := map[string]*big.Rat{}
	for i := 0; i+1 < len(pairs); i += 2 {
		holdings[pairs[i]] = rat(pairs[i+1])
	}
	return holdings
}

// rows lists the test account's snapshot balances as "day unit amount", and its valuations as "day = amount unit".
func rows(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	return testdb.Lines(t, pool, `
		SELECT to_char(b.as_of, 'YYYY-MM-DD') || ' ' || u.symbol || ' ' || b.amount::text
		FROM balances b JOIN accounts a ON a.id = b.account_id JOIN units u ON u.id = b.unit_id
		WHERE a.institution = 'test' AND a.kind = 'exchange' AND b.statement_id IS NULL
		UNION ALL
		SELECT to_char(v.as_of, 'YYYY-MM-DD') || ' = ' || v.amount::text || ' ' || u.symbol
		FROM valuations v JOIN accounts a ON a.id = v.account_id JOIN units u ON u.id = v.unit_id
		WHERE a.institution = 'test'
		ORDER BY 1`)
}

func TestASnapshotReplacesTheDaysAndPutsWhatTheAccountNoLongerHoldsAtZero(t *testing.T) {
	pool := testdb.Pool(t)
	store := func(on int, snapshot Snapshot) {
		t.Helper()
		if err := Store(t.Context(), pool, "test", time.Date(2026, 11, on, 0, 0, 0, 0, time.UTC), snapshot, History{}); err != nil {
			t.Fatal(err)
		}
	}
	store(8, Snapshot{Holdings: held("BTC", "0.1", "USDT", "500", "DUST", "3"), Valuation: &Value{Unit: "USDT", Amount: big.NewRat(9000, 1)}})
	// A later fetch the same day replaces the day's snapshot, valuation included.
	store(8, Snapshot{Holdings: held("BTC", "0.2", "USDT", "500", "DUST", "3"), Valuation: &Value{Unit: "USDT", Amount: big.NewRat(18000, 1)}})
	// Sold BTC and DUST: both at 0 that day. No valuation that day.
	store(9, Snapshot{Holdings: held("USDT", "600", "ETH", "0")})
	// Nothing to put at 0 again.
	store(10, Snapshot{Holdings: held("USDT", "600")})

	assertRows(t, "rows", rows(t, pool), []string{
		"2026-11-08 = 18000 USDT",
		"2026-11-08 BTC 0.2",
		"2026-11-08 DUST 3",
		"2026-11-08 USDT 500",
		"2026-11-09 BTC 0",
		"2026-11-09 DUST 0",
		"2026-11-09 USDT 600",
		"2026-11-10 USDT 600",
	})
}

func TestAnExchangesPricesAreKeptAsOfTheFetchOnePerCoinAndDay(t *testing.T) {
	pool := testdb.Pool(t)
	store := func(hour int, btc string) {
		t.Helper()
		snapshot := Snapshot{Holdings: held("BTC", "0.1", "BGB", "10", "USDT", "5")}
		snapshot.price("BTC", "USDT", rat(btc))
		snapshot.price("BGB", "USDT", rat("0.85"))
		snapshot.price("USDT", "USDT", rat("1")) // never in itself
		if err := Store(t.Context(), pool, "binance", time.Date(2026, 11, 8, hour, 0, 0, 0, time.UTC), snapshot, History{}); err != nil {
			t.Fatal(err)
		}
	}
	store(1, "100000")
	store(7, "101000.5") // later the same day in Taipei: replaces the day's
	assertRows(t, "prices", testdb.Lines(t, pool, `
		SELECT u.symbol || ' ' || to_char(p.as_of AT TIME ZONE 'Asia/Taipei', 'YYYY-MM-DD HH24:MI') || ' ' || p.source || ': '
		       || p.amount::text || ' = ' || p.quote_amount::text || ' ' || q.symbol
		FROM prices p JOIN units u ON u.id = p.unit_id JOIN units q ON q.id = p.quote_unit_id
		WHERE p.source = 'binance'
		ORDER BY 1`), []string{
		"BGB 2026-11-08 15:00 binance: 1 = 0.85 USDT",
		"BTC 2026-11-08 15:00 binance: 1 = 101000.5 USDT",
	})
}

type fake struct {
	snapshot Snapshot
	err      error
	moves    []Movement
	// Each span the job asked for.
	spans *[]string
}

func (fake) Institution() string { return "test" }

func (f fake) Fetch(context.Context) (Snapshot, error) { return f.snapshot, f.err }

func (f fake) Movements(_ context.Context, from, to time.Time) ([]Movement, error) {
	if f.spans != nil {
		*f.spans = append(*f.spans, from.UTC().Format(time.DateOnly)+".."+to.UTC().Format(time.DateOnly))
	}
	var in []Movement
	for _, m := range f.moves {
		if !m.At.Before(from) && m.At.Before(to) {
			in = append(in, m)
		}
	}
	return in, nil
}

func TestTheJobStoresTheSnapshotOnTheDayInTaipeiAndNothingWhenTheExchangeFails(t *testing.T) {
	pool := testdb.Pool(t)
	// 01:00 on the 10th in Taipei.
	now := func() time.Time { return time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC) }
	job := &river.Job[FetchArgs]{Args: FetchArgs{Institution: "test"}}

	failing := NewWorker(pool, []Exchange{fake{err: errors.New("funding: 503")}}, now)
	if err := failing.Work(t.Context(), job); err == nil {
		t.Fatal("want an error for River to retry")
	}
	assertRows(t, "rows after a failed fetch", rows(t, pool), []string{})

	working := NewWorker(pool, []Exchange{fake{snapshot: Snapshot{Holdings: held("USDT", "1.5")}}}, now)
	if err := working.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	assertRows(t, "rows", rows(t, pool), []string{"2026-11-10 USDT 1.5"})

	// An exchange whose keys were removed after its job was queued: nothing to do.
	if err := working.Work(t.Context(), &river.Job[FetchArgs]{Args: FetchArgs{Institution: "gone"}}); err != nil {
		t.Fatal(err)
	}
}

func TestTheJobReadsDepositsAndWithdrawalsAMonthAtATimeFromTwoYearsBackAndWaitsOnPendingOnes(t *testing.T) {
	pool := testdb.Pool(t)
	now := time.Date(2026, 11, 14, 4, 0, 0, 0, time.UTC)
	pending := Movement{ID: "p", At: now.Add(-48 * time.Hour), Unit: "USD", Amount: big.NewRat(100, 1), Pending: true}
	var spans []string
	work := func(moves ...Movement) string {
		t.Helper()
		worker := NewWorker(pool, []Exchange{fake{snapshot: Snapshot{Holdings: held("USDT", "1")}, moves: moves, spans: &spans}}, func() time.Time { return now })
		if err := worker.Work(t.Context(), &river.Job[FetchArgs]{Args: FetchArgs{Institution: "test"}}); err != nil {
			t.Fatal(err)
		}
		return spans[len(spans)-1]
	}
	// 25 spans of 30 days from two years back; one still pending two days ago is in the last.
	for range 24 {
		work(pending)
	}
	assertRows(t, "first spans", spans[:2], []string{"2024-11-14..2024-12-14", "2024-12-14..2025-01-13"})
	if last := work(pending); last != "2026-11-04..2026-11-14" {
		t.Fatalf("last span = %s", last)
	}
	// It holds the next read back to it, until it settles; then what came since the last read.
	if got := work(pending); got != "2026-11-12..2026-11-14" {
		t.Fatalf("after a pending one: %s, want a read from it", got)
	}
	pending.Pending = false
	work(pending)
	if got := work(pending); got != "2026-11-14..2026-11-14" {
		t.Fatalf("after it settled: %s", got)
	}
}

func TestSettledMovementsAreLinesAndTheirFeesLinesOfTheirOwn(t *testing.T) {
	pool := testdb.Pool(t)
	at := time.Date(2026, 1, 26, 12, 0, 0, 0, time.UTC)
	history := History{From: at.Add(-time.Hour), To: at, Movements: []Movement{
		{ID: "withdrawal/w3", At: at.Add(-30 * time.Minute), Unit: "usdt", Amount: big.NewRat(-317713, 100), Fee: big.NewRat(1, 1), FeeUnit: "max", TxID: "0x35ab45a3"},
		{ID: "deposit/d1", At: at.Add(-20 * time.Minute), Unit: "TWD", Amount: big.NewRat(100000, 1), Memo: "12345678901123"},
		{ID: "deposit/p", At: at.Add(-10 * time.Minute), Unit: "TWD", Amount: big.NewRat(5, 1), Pending: true},
	}}
	for range 2 { // stored twice: the same lines
		if err := Store(t.Context(), pool, "test", at, Snapshot{Holdings: held("USDT", "1")}, history); err != nil {
			t.Fatal(err)
		}
	}
	assertRows(t, "lines", testdb.Lines(t, pool, `
		SELECT t.external_id || ' ' || t.description || ' ' || t.kind || ' ' || t.amount::text || ' ' || u.symbol || ' ' || coalesce(t.memo, '')
		FROM transactions t JOIN units u ON u.id = t.unit_id
		WHERE t.external_id IS NOT NULL
		ORDER BY t.external_id`), []string{
		"deposit/d1 入金 other 100000 TWD 12345678901123",
		"withdrawal/w3 提幣 other -3177.13 USDT 0x35ab45a3",
		"withdrawal/w3/fee 提幣手續費 fee -1 MAX 0x35ab45a3",
	})
}
