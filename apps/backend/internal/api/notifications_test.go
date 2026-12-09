package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/ledger"
	"github.com/hsin19/finchie/apps/backend/internal/notify"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
	"github.com/hsin19/finchie/apps/backend/internal/taipei"
)

func shortfallsIn(list NotificationList) []Notification {
	var found []Notification
	for _, n := range list.Items {
		if n.Kind == NotificationKindShortfall {
			found = append(found, n)
		}
	}
	return found
}

func TestNotificationsAreListedReadHandledAndWorkedOutAgainAfterAChange(t *testing.T) {
	e, pool := newAPI(t)
	// E.SUN's savings paid September's bill and held 5,000 at 9/30; October's bill of 9,000 is due 10/22.
	store(t, pool, "esun.eml", septemberDeposit("esun", savings, "5000", septemberLine(22, "-6350", "玉山卡款扣繳", "")))
	store(t, pool, "bill.eml", septemberBill("6350"))
	store(t, pool, "october.eml", pt.Response("esun.credit_card", pt.Bill("esun", pt.Day(10, 7), pt.Day(10, 22), "9000")))
	if err := notify.Evaluate(t.Context(), pool, taipei.At(time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), 9, 0)); err != nil {
		t.Fatal(err)
	}

	list := fetch[NotificationList](t, e, "/api/notifications?open=true")
	found := shortfallsIn(list)
	if len(found) != 1 || list.Unread != len(list.Items) {
		t.Fatalf("list = %+v, want one shortfall, every one unread", list)
	}
	n := found[0]
	esun := accountNamed(t, e, savings)
	if n.Account == nil || n.Account.Id != esun.Id || n.Account.Institution != "esun" || n.Shortfall == nil ||
		n.Shortfall.Lacks != "4000" || n.Shortfall.AsOf.String() != "2026-09-30" || n.Shortfall.Debits[0].DueDate.String() != "2026-10-22" {
		t.Fatalf("notification = %+v, want E.SUN's savings 4,000 short of October's bill", n)
	}

	post(t, e, http.StatusNoContent, "/api/notifications/read", fmt.Sprintf(`{"ids": [%d]}`, n.Id))
	if after := fetch[NotificationList](t, e, "/api/notifications?open=true"); after.Unread != list.Unread-1 {
		t.Fatalf("unread after reading = %d, want %d", after.Unread, list.Unread-1)
	}
	post(t, e, http.StatusNoContent, "/api/notifications/handle", fmt.Sprintf(`{"ids": [%d], "handled": true}`, n.Id))
	if handled := shortfallsIn(fetch[NotificationList](t, e, "/api/notifications?open=true")); len(handled) != 1 || handled[0].HandledAt == nil {
		t.Fatalf("handled = %+v", handled)
	}

	// A change the owner makes works them out again, today: October's bill is long due, so nothing is
	// still to come out of the account.
	patch(t, e, http.StatusNoContent, accountPath(esun.Id), `{"name": "薪轉"}`)
	if open := shortfallsIn(fetch[NotificationList](t, e, "/api/notifications?open=true")); len(open) != 0 {
		t.Fatalf("open after the change = %+v, want none", open)
	}
	all := shortfallsIn(fetch[NotificationList](t, e, "/api/notifications"))
	if len(all) != 1 || all[0].ResolvedAt == nil || all[0].Account.Name == nil || *all[0].Account.Name != "薪轉" {
		t.Fatalf("all = %+v, want it resolved, under the account's new name", all)
	}
}

// Notifications store their facts when raised (notify.Facts), and accounts work theirs out when read:
// on the same day, the two must read alike.
func TestANoticeReadsAsItsAccountShowsIt(t *testing.T) {
	e, pool := newAPI(t)
	store(t, pool, "esun.eml", septemberDeposit("esun", savings, "5000", septemberLine(22, "-6350", "玉山卡款扣繳", "")))
	store(t, pool, "bill.eml", septemberBill("6350"))
	store(t, pool, "october.eml", pt.Response("esun.credit_card", pt.Bill("esun", pt.Day(10, 7), pt.Day(10, 22), "9000")))
	// The newest expiries are read as of the real today (LatestExpiries), so these lapse a month from it.
	by := time.Now().AddDate(0, 1, 0)
	store(t, pool, "points.eml", cathayBill(10, program("小樹點(信用卡)", "3190", lapsing("88", int32(by.Year()), int32(by.Month()), int32(by.Day()))))) //nolint:gosec // a date

	first := func(s *[]Shortfall) any {
		if s == nil {
			return nil
		}
		return (*s)[0]
	}
	for _, c := range []struct {
		kind NotificationKind
		now  time.Time
		read func(Notification, Account) (stored, worked any)
	}{
		// E.SUN's savings are 4,000 short of October's bill on 10/15.
		{NotificationKindShortfall, taipei.At(time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), 9, 0), func(n Notification, a Account) (any, any) {
			return n.Shortfall, first(a.Shortfalls)
		}},
		{NotificationKindLapsing, time.Now(), func(n Notification, a Account) (any, any) { return n.Lapsing, a.NextLapse }},
	} {
		if err := notify.Evaluate(t.Context(), pool, c.now); err != nil {
			t.Fatal(err)
		}
		accounts, err := ledger.ReadAccounts(t.Context(), dbq.New(pool), nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, n := range fetch[NotificationList](t, e, "/api/notifications").Items {
			if n.Kind != c.kind {
				continue
			}
			found = true
			i := slices.IndexFunc(accounts, func(a ledger.AccountNow) bool { return a.ID == n.Account.Id })
			stored, worked := c.read(n, toAccount(accounts[i], taipei.Today(c.now)))
			if a, b := jsonOf(t, stored), jsonOf(t, worked); a != b {
				t.Errorf("%s: notification %s, account %s", c.kind, a, b)
			}
		}
		if !found {
			t.Errorf("no %s notification", c.kind)
		}
	}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}
