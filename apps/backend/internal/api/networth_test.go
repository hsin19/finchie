package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
)

// Synthetic figures (ADR 0006).

func TestALoanTheOwnerKeepsIsALiabilityThatCountsAgainstThem(t *testing.T) {
	e, pool := newAPI(t)
	storeDeposit(t, pool, 9, "50000")
	loan := open(t, e, AccountKindLoan, "房貸")
	hold(t, e, http.StatusNoContent, loan, `[{"unit": "TWD", "amount": "800000", "expiries": []}]`)

	if account := accountOf(t, e, loan); account.Side != Liability || account.Worth == nil || *account.Worth != "-800000.00" || account.Balances[0].Amount != "800000" {
		t.Fatalf("loan = %+v", account)
	}
	net := fetch[NetWorth](t, e, "/api/net-worth")
	if net.Assets != "50000.00" || net.Liabilities != "-800000.00" || net.Net != "-750000.00" {
		t.Fatalf("net worth = %+v", net)
	}
	// Kept by hand, it says nothing of how current anything else is.
	if net.CompleteAsOf == nil || net.CompleteAsOf.String() != "2026-09-30" {
		t.Fatalf("complete as of %v", net.CompleteAsOf)
	}
}

func TestNetWorthOnADayIsEachAccountThenAtThatDaysPrices(t *testing.T) {
	e, pool := newAPI(t)
	// July closes at 1000; 500 comes in on 8/10; August's statement closes at 1500, September's at 1200.
	storeDeposit(t, pool, 7, "1000", depositLine{day: 5, amount: "1000", after: "1000", description: "薪資"})
	storeDeposit(t, pool, 8, "1500", depositLine{day: 10, amount: "500", after: "1500", description: "轉入"})
	storeDeposit(t, pool, 9, "1200", depositLine{day: 20, amount: "-300", after: "1200", description: "轉出"})
	// US$10 from 8/31, worth NT$30 a dollar until a rate of 9/15 says 32.
	store(t, pool, "dollars.eml", pt.Response("esun.deposit", pt.Deposit("esun", pt.Day(8, 1), pt.Day(8, 31),
		pt.DepositAccount("7777777***777", "外幣活存", []*parserv2.Balance{pt.Balance("USD", pt.Day(8, 31), "10")}))))
	rate(t, pool, "2026-08-01", "USD", "0.0333333333333333333")
	rate(t, pool, "2026-09-15", "USD", "0.03125")

	// Before anything was reported, nothing; 8/15 is July's 1000 and the 500 of 8/10 since.
	if n := fetch[NetWorth](t, e, "/api/net-worth?on=2026-06-30"); n.Net != "0.00" || len(n.ByKind) != 0 {
		t.Fatalf("on 6/30 = %+v", n)
	}
	// 9/10: 1500 and US$10 at 30; 9/30: 1200 and US$10 at 32.
	for day, want := range map[string]string{"2026-08-15": "1500.00", "2026-09-10": "1800.00", "2026-09-30": "1520.00"} {
		if got := netOn(t, e, day); got != want {
			t.Errorf("on %s = %s, want %s", day, got, want)
		}
	}

	history := fetch[[]NetWorthPoint](t, e, "/api/net-worth/history?from=2026-07-15&to=2026-09-30")
	got := mapped(history, func(p NetWorthPoint) string { return fmt.Sprintf("%s %s %v", p.On, p.Net, p.Complete) })
	// Month ends; the dollars' account last reported on 8/31, so only up to then is exact.
	if want := []string{"2026-07-31 1000.00 true", "2026-08-31 1800.00 true", "2026-09-30 1520.00 false"}; !slices.Equal(got, want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
	// The owner confirms the dollars have not moved: they stand through today, until the day to look again.
	dollars := accountNamed(t, e, "7777777***777")
	if !slices.Equal(history[2].Behind, []int64{dollars.Id}) || len(history[0].Behind) != 0 || len(history[1].Behind) != 0 {
		t.Fatalf("behind = %v, %v, %v; want only dollars on 9/30", history[0].Behind, history[1].Behind, history[2].Behind)
	}
	patch(t, e, http.StatusNoContent, accountPath(dollars.Id), `{"checkAgainOn": "2099-01-01"}`)
	history = fetch[[]NetWorthPoint](t, e, "/api/net-worth/history?from=2026-07-15&to=2026-09-30")
	if last := history[len(history)-1]; !last.Complete || len(last.Behind) != 0 {
		t.Fatalf("after confirming: %+v, want 9/30 exact with no behind", last)
	}
	if n := fetch[NetWorth](t, e, "/api/net-worth"); slices.Contains(n.Behind, dollars.Id) {
		t.Fatalf("behind = %v: a confirmed account is current", n.Behind)
	}
	if daily := fetch[[]NetWorthPoint](t, e, "/api/net-worth/history?from=2026-09-01&to=2026-09-03&step=day"); len(daily) != 3 {
		t.Fatalf("daily = %+v", daily)
	}
	for _, bad := range []string{"from=2026-09-30&to=2026-09-01", "from=2020-01-01&to=2026-12-31&step=day"} {
		send(t, e, http.StatusBadRequest, http.MethodGet, "/api/net-worth/history?"+bad, "")
	}
}

func TestTheOwnerRecordsWhatIsHeldOrOwedAsAPositiveNumber(t *testing.T) {
	e, _ := newAPI(t)
	loan := open(t, e, AccountKindLoan, "房貸")
	points := open(t, e, AccountKindPoints, "航空")
	for _, refused := range []struct {
		id             int64
		holdings, says string
	}{
		// A negative principal would count the loan as an asset.
		{loan, `[{"unit": "TWD", "amount": "-800000", "expiries": []}]`, "what is owed as a positive number"},
		{points, `[{"unit": "哩程", "amount": "-1", "expiries": []}]`, "what is held as a positive number"},
		{points, `[{"unit": "哩程", "amount": "1000", "expiries": [{"amount": "-100", "by": "2027-01-31"}]}]`, "what lapses"},
	} {
		if got := hold(t, e, http.StatusBadRequest, refused.id, refused.holdings).Body.String(); !strings.Contains(got, refused.says) {
			t.Fatalf("%s: %s, want it to say %q", refused.holdings, got, refused.says)
		}
	}
	if net := fetch[NetWorth](t, e, "/api/net-worth"); net.Net != "0.00" {
		t.Fatalf("net worth after refusals = %+v", net)
	}
}

func TestAPositionKeepsTheFractionOfAShare(t *testing.T) {
	e, pool := newAPI(t)
	store(t, pool, "fractional.eml", pt.Response("skis.securities", pt.Securities("skis", "12**345", pt.Day(7, 1), pt.Day(8, 4),
		[]*parserv2.Balance{pt.Balance("範例基金", pt.Day(8, 4), "10.5")})))
	if positions := deref(accountOf(t, e, accountNamed(t, e, "12**345").Id).Positions); len(positions) != 1 || positions[0].Shares != "10.5" {
		t.Fatalf("positions = %+v", positions)
	}
}
