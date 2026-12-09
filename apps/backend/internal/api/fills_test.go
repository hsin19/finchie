package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"

	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
)

// Synthetic figures (ADR 0006).

// netOn is what the owner was worth at the end of a day.
func netOn(t *testing.T, e *echo.Echo, day string) string {
	t.Helper()
	return fetch[NetWorth](t, e, "/api/net-worth?on="+day).Net
}

const augustsGap = `{"unit": "TWD", "from": "2026-07-31", "to": "2026-09-30"}`

// storeJuly stores July's statement with a line, so the account is one whose statements show its lines:
// a balance that moves with none to show it is a gap.
func storeJuly(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	storeDeposit(t, pool, 7, "1000", depositLine{day: 10, amount: "200", after: "1000", description: "利息"})
}

// augustLost stores July's statement and September's, closing at september, as if August's were lost,
// and returns the account's path.
func augustLost(t *testing.T, e *echo.Echo, pool *pgxpool.Pool, september string) string {
	t.Helper()
	storeJuly(t, pool)
	storeDeposit(t, pool, 9, september)
	return accountPath(accountNamed(t, e, savings).Id)
}

func TestTheOwnerFillsAGapWhoseReportsAreLost(t *testing.T) {
	e, pool := newAPI(t)
	// August's statement never arrived: 500 came in that no line shows.
	path := augustLost(t, e, pool, "1500")
	if gaps := accountNamed(t, e, savings).Gaps; len(gaps) != 1 || gaps[0].Unseen != "500" {
		t.Fatalf("gaps = %+v", gaps)
	}
	if got := netOn(t, e, "2026-09-15"); got != "1000.00" {
		t.Fatalf("net worth mid-September before the fill = %s, want July's balance", got)
	}

	fill := decode[GapFill](t, post(t, e, http.StatusCreated, path+"/fills", augustsGap))
	// The last day no statement covers: September's starts on 9/1.
	if fill.Amount != "500" || fill.On.String() != "2026-08-31" || fill.From.String() != "2026-07-31" || fill.To.String() != "2026-09-30" {
		t.Fatalf("fill = %+v", fill)
	}
	if detail := fetch[AccountDetail](t, e, path); len(detail.Gaps) != 0 || len(detail.Fills) != 1 || detail.Fills[0].Id != fill.Id {
		t.Fatalf("after the fill: gaps %+v, fills %+v", detail.Gaps, detail.Fills)
	}
	if len(accountNamed(t, e, savings).Gaps) != 0 {
		t.Fatal("the account list still flags the gap")
	}
	// Counted from the day it moved: the rest of September is right, the day before it is as it was.
	for day, want := range map[string]string{"2026-09-15": "1500.00", "2026-08-30": "1000.00"} {
		if got := netOn(t, e, day); got != want {
			t.Errorf("net worth on %s = %s, want %s", day, got, want)
		}
	}
	// Among the account's lines, one for the whole period, as a passbook prints what went unprinted: on
	// the last day no statement covers, with the balance it leaves, above July's line.
	lines := fetch[[]AccountLine](t, e, path+"/lines")
	if len(lines) != 2 || lines[0].Fill == nil || lines[0].Fill.Id != fill.Id || lines[0].Fill.From.String() != "2026-07-31" ||
		lines[0].StatementId != nil || lines[0].Date.String() != "2026-08-31" || lines[0].Amount != "500" ||
		lines[0].Balance == nil || *lines[0].Balance != "1500" || lines[1].Description != "利息" || lines[1].Fill != nil {
		t.Fatalf("lines = %+v", lines)
	}
	// It is no transaction: no search or total sees it.
	if found := search(t, e, ""); len(found.Items) != 1 || found.Items[0].Description != "利息" {
		t.Fatalf("transactions = %+v, want July's line alone", found.Items)
	}
	post(t, e, http.StatusConflict, path+"/fills", augustsGap)

	// August's statement turns up after all: its lines show the 500, and the fill no longer counts.
	storeDeposit(t, pool, 8, "1500", depositLine{day: 15, amount: "500", after: "1500", description: "薪資"})
	if detail := fetch[AccountDetail](t, e, path); len(detail.Gaps) != 0 || len(detail.Fills) != 0 {
		t.Fatalf("with August's statement: gaps %+v, fills %+v", detail.Gaps, detail.Fills)
	}
	for _, line := range fetch[[]AccountLine](t, e, path+"/lines") {
		if line.Fill != nil {
			t.Fatalf("the fill is still a line once August's statement covers its days: %+v", line)
		}
	}
	if got := netOn(t, e, "2026-09-15"); got != "1500.00" {
		t.Fatalf("net worth mid-September = %s, want the 500 counted once", got)
	}
}

func TestTakingAFillBackShowsTheGapAgain(t *testing.T) {
	e, pool := newAPI(t)
	path := augustLost(t, e, pool, "1500")
	fill := decode[GapFill](t, post(t, e, http.StatusCreated, path+"/fills", augustsGap))

	fillPath := fmt.Sprintf("%s/fills/%d", path, fill.Id)
	send(t, e, http.StatusNoContent, http.MethodDelete, fillPath, "")
	if detail := fetch[AccountDetail](t, e, path); len(detail.Gaps) != 1 || len(detail.Fills) != 0 {
		t.Fatalf("after taking it back: gaps %+v, fills %+v", detail.Gaps, detail.Fills)
	}
	send(t, e, http.StatusNotFound, http.MethodDelete, fillPath, "")
}

func TestOnlyAGapAnAccountHasCanBeFilled(t *testing.T) {
	e, pool := newAPI(t)
	storeJuly(t, pool)
	storeDeposit(t, pool, 8, "1000")
	// July and August join up: nothing to fill.
	post(t, e, http.StatusConflict, accountPath(accountNamed(t, e, savings).Id)+"/fills", `{"unit": "TWD", "from": "2026-07-31", "to": "2026-08-31"}`)
}

func TestAFillCarriesTheOwnersMemo(t *testing.T) {
	e, pool := newAPI(t)
	path := augustLost(t, e, pool, "1500")

	// Filled in one click, with nothing to write; a memo is for later.
	fill := decode[GapFill](t, post(t, e, http.StatusCreated, path+"/fills", augustsGap))
	if fill.Memo != nil {
		t.Fatalf("memo of a fill made in one click = %q", *fill.Memo)
	}
	fillPath := fmt.Sprintf("%s/fills/%d", path, fill.Id)
	patch(t, e, http.StatusNoContent, fillPath, `{"memo": "  八月的信被刪了  "}`)
	if fills := fetch[AccountDetail](t, e, path).Fills; len(fills) != 1 || fills[0].Memo == nil || *fills[0].Memo != "八月的信被刪了" {
		t.Fatalf("fills = %+v", fills)
	}
	if lines := fetch[[]AccountLine](t, e, path+"/lines"); lines[0].Fill == nil || lines[0].Memo == nil || *lines[0].Memo != "八月的信被刪了" {
		t.Fatalf("the fill's line = %+v, want its memo", lines[0])
	}

	// September read differently: the fill is set aside and the gap shows again. Filled again, it keeps
	// what the owner wrote.
	storeDeposit(t, pool, 9, "1600")
	if gaps := fetch[AccountDetail](t, e, path).Gaps; len(gaps) != 1 || gaps[0].Unseen != "600" {
		t.Fatalf("gaps after September changed = %+v", gaps)
	}
	again := decode[GapFill](t, post(t, e, http.StatusCreated, path+"/fills", augustsGap))
	if again.Amount != "600" || again.Memo == nil || *again.Memo != "八月的信被刪了" {
		t.Fatalf("filled again = %+v", again)
	}

	// An empty one clears it.
	patch(t, e, http.StatusNoContent, fillPath, `{"memo": " "}`)
	if fills := fetch[AccountDetail](t, e, path).Fills; len(fills) != 1 || fills[0].Memo != nil {
		t.Fatalf("fills after clearing = %+v", fills)
	}
	patch(t, e, http.StatusNotFound, path+"/fills/999", `{"memo": "x"}`)
}

func TestAFillIsNeverTakenForATransfer(t *testing.T) {
	e, pool := newAPI(t)
	// 6,350 left the account in August with no line to show it: just what a card bill paid that day.
	path := augustLost(t, e, pool, "-5350")
	post(t, e, http.StatusCreated, path+"/fills", augustsGap)
	store(t, pool, "bill.eml", pt.Response("esun.credit_card", pt.Bill("esun", pt.Day(9, 7), pt.Day(9, 22), "0",
		pt.CardLine(pt.Day(8, 31), "繳款", parserv2.LineKind_LINE_KIND_PAYMENT, "-6350"))))

	for _, line := range fetch[[]AccountLine](t, e, path+"/lines") {
		if line.Fill != nil && line.Counterpart != nil {
			t.Fatalf("the fill was linked to %+v: it is what moved over a month, net, not a payment", line.Counterpart)
		}
	}
}
