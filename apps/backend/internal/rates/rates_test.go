package rates

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/riverqueue/river"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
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

func TestRatesComeFromTheMirrorWhenTheFirstFeedFailsAndAreKeptExactly(t *testing.T) {
	pool := testdb.Pool(t)
	// The units some account holds or held; not EUR.
	if _, err := dbq.New(pool).EnsureUnits(t.Context(), dbq.EnsureUnitsParams{Kind: "money", Symbols: []string{"USD", "USDT", "BTC", "XYZ"}}); err != nil {
		t.Fatal(err)
	}
	// The feed's shape; the figures are made up.
	mirror := serve(t, `{"date": "2026-11-07", "twd": {"twd": 1, "usd": 0.030503548, "USDT": 0.0305, "btc": 4.0260888e-7, "xyz": 0, "eur": 0.027}}`)
	worker := NewWorker(pool, http.DefaultClient, []string{serve(t, ""), mirror})
	for range 2 { // a second run the same day replaces, not duplicates
		if err := worker.Work(t.Context(), &river.Job[FetchArgs]{}); err != nil {
			t.Fatal(err)
		}
	}
	got := testdb.Lines(t, pool, `
		SELECT to_char(p.as_of AT TIME ZONE 'Asia/Taipei', 'YYYY-MM-DD HH24:MI') || ' ' || p.source || ' ' || p.amount::text || ' '
		       || u.symbol || ' = ' || p.quote_amount::text || ' ' || q.symbol
		FROM prices p JOIN units u ON u.id = p.unit_id JOIN units q ON q.id = p.quote_unit_id
		WHERE u.kind = 'money'
		ORDER BY u.symbol`)
	// Upper case, the rate as printed, a tiny one in exponent notation exactly, as of the start of the
	// feed's day in Taipei; no zero rate, since nothing could be divided by it, no NT$ in itself, and no
	// unit no account holds.
	want := []string{
		"2026-11-07 00:00 fawaz 0.00000040260888 BTC = 1 TWD",
		"2026-11-07 00:00 fawaz 0.030503548 USD = 1 TWD",
		"2026-11-07 00:00 fawaz 0.0305 USDT = 1 TWD",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rates = %v, want %v", got, want)
	}
}

func TestNoFeedMeansAnErrorForRiverToRetry(t *testing.T) {
	broken := serve(t, `{"date": "not a date"}`)
	if err := NewWorker(testdb.Pool(t), http.DefaultClient, []string{broken}).Work(t.Context(), &river.Job[FetchArgs]{}); err == nil {
		t.Fatal("want an error")
	}
}
