package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
)

// open creates an account the owner keeps and returns its id.
func open(t *testing.T, e *echo.Echo, kind AccountKind, name string) int64 {
	t.Helper()
	return decode[AccountCreated](t, post(t, e, http.StatusCreated, "/api/accounts", fmt.Sprintf(`{"kind": %q, "name": %q}`, kind, name))).Id
}

// hold reports what an account the owner keeps holds today.
func hold(t *testing.T, e *echo.Echo, want int, id int64, holdings string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, e, want, http.MethodPut, accountPath(id)+"/holdings", `{"holdings": `+holdings+`}`)
}

func heldOf(a AccountDetail) map[string]string {
	held := map[string]string{}
	for _, b := range a.Balances {
		held[b.Unit] = b.Amount
	}
	return held
}

func TestTheOwnerKeepsAnAccountOfAnyKindHoldingWhatTheyReport(t *testing.T) {
	e, pool := newAPI(t)
	id := open(t, e, AccountKindPoints, "飯店會員")
	// No unit to begin with: it holds nothing yet.
	// The name it is opened with is its own, as a bank's account has the bank's.
	if a := accountOf(t, e, id); a.Institution != "owner" || *a.Label != "飯店會員" || a.Name != nil || a.Number != "" || len(a.Balances) != 0 || a.Worth != nil {
		t.Fatalf("new account = %+v", a)
	}

	// Several programs, each with what will lapse when.
	hold(t, e, http.StatusNoContent, id, `[{"unit": "飯店點數", "amount": "40,000", "expiries": [{"amount": "40000", "by": "2099-02-01"}]},
		{"unit": "免費房券", "amount": "2", "expiries": []}]`)
	a := accountOf(t, e, id)
	if held := heldOf(a); len(held) != 2 || held["飯店點數"] != "40000" || held["免費房券"] != "2" || a.Balances[0].StatementId != nil {
		t.Fatalf("balances = %+v", a.Balances)
	}
	// Snapshots the owner gives have no lines to join them.
	if a.Continuity != Unknown || len(a.Expiries) != 1 || a.Expiries[0].Unit != "飯店點數" || a.Expiries[0].By.String() != "2099-02-01" {
		t.Fatalf("continuity %s, expiries %+v", a.Continuity, a.Expiries)
	}

	// Later the same day the day's snapshot is replaced whole: the program no longer listed is gone.
	hold(t, e, http.StatusNoContent, id, `[{"unit": "飯店點數", "amount": "45000", "expiries": []}]`)
	if a := accountOf(t, e, id); len(a.Balances) != 1 || a.Balances[0].Amount != "45000" || len(a.History) != 1 || len(a.Expiries) != 0 {
		t.Fatalf("after update: balances %+v, history %+v, expiries %+v", a.Balances, a.History, a.Expiries)
	}

	// Of any kind but a card's; its units are the kind's: money upper case, like a source's.
	cash := open(t, e, AccountKindDeposit, "現金")
	hold(t, e, http.StatusNoContent, cash, `[{"unit": "twd", "amount": "1500", "expiries": []}, {"unit": "JPY", "amount": "3000", "expiries": []}]`)
	if held := heldOf(accountOf(t, e, cash)); held["TWD"] != "1500" || held["JPY"] != "3000" {
		t.Fatalf("cash = %v", held)
	}
	post(t, e, http.StatusBadRequest, "/api/accounts", `{"kind": "credit_card", "name": "卡"}`)

	for _, body := range []string{
		`[{"unit": " ", "amount": "1", "expiries": []}]`,
		`[{"unit": "A", "amount": "many", "expiries": []}]`,
		`[{"unit": "A", "amount": "1", "expiries": []}, {"unit": "A", "amount": "2", "expiries": []}]`,
	} {
		hold(t, e, http.StatusBadRequest, id, body)
	}
	// What a source reports is not kept by hand.
	storeDeposit(t, pool, 9, "1000")
	hold(t, e, http.StatusBadRequest, accountNamed(t, e, savings).Id, `[]`)
}

func TestNoTwoAccountsHaveOneNameAndOneWithoutAPrintedNumberTakesAnyAsItsOwn(t *testing.T) {
	e, pool := newAPI(t)
	mine := open(t, e, AccountKindPoints, "我的會員")
	theirs := open(t, e, AccountKindPoints, "家人的會員")
	// One program in both, each with its own points.
	hold(t, e, http.StatusNoContent, mine, `[{"unit": "飯店點數", "amount": "1000", "expiries": []}]`)
	hold(t, e, http.StatusNoContent, theirs, `[{"unit": "飯店點數", "amount": "250", "expiries": []}]`)
	if m, o := accountOf(t, e, mine), accountOf(t, e, theirs); m.Balances[0].Amount != "1000" || o.Balances[0].Amount != "250" ||
		*m.Balances[0].UnitId != *o.Balances[0].UnitId {
		t.Fatalf("mine %+v, theirs %+v", m.Balances, o.Balances)
	}

	post(t, e, http.StatusConflict, "/api/accounts", `{"kind": "points", "name": " 我的會員 "}`)
	// Any account's name, a source's included.
	storeDeposit(t, pool, 9, "1000")
	deposit := accountPath(accountNamed(t, e, savings).Id)
	path := accountPath(theirs)
	patch(t, e, http.StatusConflict, path, `{"name": "我的會員"}`)
	patch(t, e, http.StatusNoContent, path, `{"name": "家人"}`)
	// No source prints its number: the owner's membership number, as typed.
	patch(t, e, http.StatusNoContent, path, `{"fullNumber": " MB-1234 "}`)
	patch(t, e, http.StatusConflict, deposit, `{"name": "家人"}`)
	if a := accountOf(t, e, theirs); *a.Name != "家人" || *a.FullNumber != "MB-1234" {
		t.Fatalf("renamed: %v %v", *a.Name, a.FullNumber)
	}

	// Cleared, an account goes by its own name again, unless another has taken it meanwhile.
	patch(t, e, http.StatusNoContent, deposit, `{"name": "家人的會員"}`)
	patch(t, e, http.StatusConflict, path, `{"name": ""}`)
	patch(t, e, http.StatusNoContent, deposit, `{"name": ""}`)
	patch(t, e, http.StatusNoContent, path, `{"name": ""}`)
	if a := accountOf(t, e, theirs); a.Name != nil || *a.Label != "家人的會員" {
		t.Fatalf("cleared: name %v, label %v", a.Name, a.Label)
	}
}
