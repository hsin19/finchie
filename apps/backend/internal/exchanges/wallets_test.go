package exchanges

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"testing"
)

func rat(s string) *big.Rat {
	r, err := quantity(decimal(s))
	if err != nil {
		panic(err)
	}
	return r
}

// assertSnapshot compares holdings and the valuation ("10460.2 USDT"), each to two places.
func assertSnapshot(t *testing.T, snapshot Snapshot, holdings map[string]string, valuation string) {
	t.Helper()
	got, want := map[string]string{}, map[string]string{}
	for unit, amount := range snapshot.Holdings {
		got[unit] = amount.FloatString(2)
	}
	for unit, amount := range holdings {
		want[unit] = rat(amount).FloatString(2)
	}
	if !maps.Equal(got, want) {
		t.Fatalf("holdings = %v, want %v", got, want)
	}
	amount, unit, _ := strings.Cut(valuation, " ")
	if v := snapshot.Valuation; v == nil || v.Unit != unit || v.Amount.FloatString(2) != rat(amount).FloatString(2) {
		t.Fatalf("valuation = %+v, want %s", v, valuation)
	}
}

// assertPrices compares each coin's price, as "60000 USDT".
func assertPrices(t *testing.T, snapshot Snapshot, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for coin, p := range snapshot.Prices {
		got[coin] = p.Amount.RatString() + " " + p.Unit
	}
	if !maps.Equal(got, want) {
		t.Fatalf("prices = %v, want %v", got, want)
	}
}

func assertRows(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s =\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// assertMovements compares movements shown as "id time unit amount (fee unit) txid memo pending".
func assertMovements(t *testing.T, moves []Movement, err error, want ...string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, m := range moves {
		fee := ""
		if m.Fee != nil && m.Fee.Sign() != 0 {
			fee = " fee " + m.Fee.RatString() + " " + m.FeeUnit
		}
		rows = append(rows, fmt.Sprintf("%s %s %s %s%s tx=%s memo=%s pending=%v", m.ID, m.At.UTC().Format("2006-01-02 15:04"), m.Unit, m.Amount.RatString(), fee, m.TxID, m.Memo, m.Pending))
	}
	assertRows(t, "movements", rows, want)
}

func TestPricesComeFromAUSDTMarketElseABTCOne(t *testing.T) {
	prices := usdtPrices(map[string]*big.Rat{"BTCUSDT": rat("60000"), "ETHBTC": rat("0.05"), "ETHUSDT": rat("3001"), "XYZBTC": rat("0.0001")})
	for coin, want := range map[string]string{"USDT": "1", "BTC": "60000", "ETH": "3001", "XYZ": "6"} {
		if got := prices[coin]; got == nil || got.FloatString(2) != rat(want).FloatString(2) {
			t.Fatalf("%s = %v, want %s", coin, got, want)
		}
	}
}
