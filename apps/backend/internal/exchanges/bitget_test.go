package exchanges

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeBitget serves Bitget's tickers, accounts, and deposits and withdrawals, newest first, a page at a
// time below idLessThan; as Bitget does, it refuses a request not signed with the secret, or a history
// without its span.
func fakeBitget(t *testing.T, deposits, withdrawals []bitgetMovement) *Bitget {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "00000", "msg": "success", "data": data})
		}
		if r.URL.Path == "/api/v2/spot/market/tickers" {
			reply(json.RawMessage(`[{"symbol": "BTCUSDT", "lastPr": "60000"}, {"symbol": "BGBUSDT", "lastPr": "1.5"}]`))
			return
		}
		mac := hmac.New(sha256.New, []byte("secret"))
		mac.Write([]byte(r.Header.Get("ACCESS-TIMESTAMP") + r.Method + r.URL.RequestURI()))
		if r.Header.Get("ACCESS-KEY") != "key" || r.Header.Get("ACCESS-PASSPHRASE") != "phrase" ||
			r.Header.Get("ACCESS-SIGN") != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code": "40009", "msg": "sign signature error", "data": null}`))
			return
		}
		if listing, ok := map[string]string{
			"/api/v2/account/all-account-balance": `[{"accountType": "spot", "usdtBalance": "6150"}, {"accountType": "funding", "usdtBalance": "20"},
				{"accountType": "earn", "usdtBalance": "150"}, {"accountType": "futures", "usdtBalance": "500"}, {"accountType": "bots", "usdtBalance": "0"}]`,
			"/api/v2/spot/account/assets": `[{"coin": "BTC", "available": "0.1", "frozen": "0", "locked": "0", "limitAvailable": "0"},
				{"coin": "BGB", "available": "100", "frozen": "0", "locked": "0"}]`,
			"/api/v2/account/funding-assets": `[{"coin": "USDT", "available": "20", "frozen": "0", "usdtValue": "20"}]`,
			"/api/v2/earn/account/assets":    `[{"coin": "BGB", "amount": "100"}]`,
		}[r.URL.Path]; ok {
			reply(json.RawMessage(listing))
			return
		}
		q := r.URL.Query()
		if q.Get("startTime") == "" || q.Get("endTime") == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code": "400172", "msg": "Parameter verification failed"}`))
			return
		}
		rows := map[string][]bitgetMovement{"/api/v2/spot/wallet/deposit-records": deposits, "/api/v2/spot/wallet/withdrawal-records": withdrawals}[r.URL.Path]
		if before := q.Get("idLessThan"); before != "" {
			rows = rows[slices.IndexFunc(rows, func(m bitgetMovement) bool { return m.OrderID == before })+1:]
		}
		if rows = rows[:min(len(rows), bitgetPage)]; len(rows) == 0 {
			reply(nil) // Bitget's "no records"
			return
		}
		reply(rows)
	}))
	t.Cleanup(server.Close)
	g := NewBitget("key", "secret", "phrase", server.Client())
	g.baseURL = server.URL
	return g
}

func TestBitgetListsSpotFundingAndEarnByCoinAndTheRestByValue(t *testing.T) {
	g := fakeBitget(t, nil, nil)
	snapshot, err := g.Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// BGB: spot 100 and earn 100. USDT: funding 20 and futures 500.
	assertSnapshot(t, snapshot, map[string]string{"BTC": "0.1", "BGB": "200", "USDT": "520"}, "6820 USDT")

	g.passphrase = "wrong"
	if _, err := g.Fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "40009") {
		t.Fatalf("a refused key: err = %v", err)
	}
}

func TestBitgetReadsItsDepositsAndWithdrawalsAPageAtATime(t *testing.T) {
	// A page of failed deposits and one more: the last one is on the second page.
	var deposits []bitgetMovement
	for i := range bitgetPage {
		deposits = append(deposits, bitgetMovement{OrderID: fmt.Sprintf("f%d", i), Coin: "USDT", Size: "1", Status: "fail", CTime: "1769429220000"})
	}
	deposits = append(deposits, bitgetMovement{OrderID: "d1", TradeID: "0x35ab45a3", Coin: "USDT", Size: "3177.13", Status: "success", CTime: "1769429220000"})
	withdrawals := []bitgetMovement{
		{OrderID: "w1", TradeID: "0x69bfd941", Coin: "ETH", Size: "0.00999", Fee: "-0.0002", Status: "success", CTime: "1767368700000"},
		{OrderID: "w2", TradeID: "", Coin: "ETH", Size: "1", Fee: "-0.0002", Status: "pending", CTime: "1767368700000"},
	}
	from, to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	moves, err := fakeBitget(t, deposits, withdrawals).Movements(t.Context(), from, to)
	assertMovements(t, moves, err,
		"deposit/d1 2026-01-26 12:07 USDT 317713/100 tx=0x35ab45a3 memo= pending=false",
		"withdrawal/w1 2026-01-02 15:45 ETH -999/100000 fee 1/5000 ETH tx=0x69bfd941 memo= pending=false",
		"withdrawal/w2 2026-01-02 15:45 ETH -1 fee 1/5000 ETH tx= memo= pending=true",
	)
	// None at all is no error.
	moves, err = fakeBitget(t, nil, nil).Movements(t.Context(), from, to)
	assertMovements(t, moves, err)
}
