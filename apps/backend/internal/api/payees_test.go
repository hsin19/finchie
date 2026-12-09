package api

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// Synthetic figures (ADR 0006).
const landlord = "00442168037069"

func TestALineIsFoundByItsCounterpartyAndByTheOwnersNameForIt(t *testing.T) {
	e, pool := newAPI(t)
	store(t, pool, "esun.eml", septemberDeposit("esun", savings, "45000",
		septemberLine(1, "-15000", "行動自轉", landlord),
		septemberLine(5, "60000", "薪資", ""),
	))
	byQuery := func(q string) TransactionSearch {
		t.Helper()
		return search(t, e, "?query="+url.QueryEscape(q))
	}

	for _, q := range []string{landlord, "037069"} {
		if found := byQuery(q); found.Total != 1 || found.Items[0].Description != "行動自轉" || found.Items[0].CounterpartyName != nil {
			t.Fatalf("%s: %+v, want the transfer, unnamed", q, found.Items)
		}
	}

	post(t, e, http.StatusNoContent, "/api/payees", fmt.Sprintf(`{"counterparty": %q, "name": " 房東 "}`, landlord))
	named := byQuery("房東")
	if named.Total != 1 || named.Items[0].CounterpartyName == nil || *named.Items[0].CounterpartyName != "房東" {
		t.Fatalf("by name = %+v", named.Items)
	}
	var shown *string
	for _, l := range linesOf(t, e, accountNamed(t, e, savings).Id) {
		if l.Counterparty != nil && *l.Counterparty == landlord {
			shown = l.CounterpartyName
		}
	}
	if shown == nil || *shown != "房東" {
		t.Fatalf("the account's line shows %v, want 房東", shown)
	}

	// An empty name forgets it.
	post(t, e, http.StatusNoContent, "/api/payees", fmt.Sprintf(`{"counterparty": %q, "name": ""}`, landlord))
	if found := byQuery("房東"); found.Total != 0 {
		t.Fatalf("after forgetting = %+v", found.Items)
	}
	post(t, e, http.StatusBadRequest, "/api/payees", `{"counterparty": "", "name": "誰"}`)
}
