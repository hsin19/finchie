package exchanges

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"
)

// answering stands between an adapter and its fake: it notes the paths asked for, and for the one it is told
// to, answers in the exchange's place.
type answering struct {
	asked  []string
	path   string
	status int
	body   string
	err    error
}

func (a *answering) RoundTrip(r *http.Request) (*http.Response, error) {
	if !slices.Contains(a.asked, r.URL.Path) {
		a.asked = append(a.asked, r.URL.Path)
	}
	if r.URL.Path != a.path {
		response, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			return nil, fmt.Errorf("ask the fake: %w", err)
		}
		return response, nil
	}
	if a.err != nil {
		return nil, a.err
	}
	return &http.Response{StatusCode: a.status, Status: http.StatusText(a.status), Body: io.NopCloser(bytes.NewBufferString(a.body)), Request: r}, nil
}

// A failure taken for an empty list reads as coins sold, or as a span in which nothing moved and which is
// never read again. The paths are the ones each adapter asks for, so an endpoint added later is tried as well.
func TestAnyCallThatFailsFailsTheFetchWhateverTheReply(t *testing.T) {
	adapters := []func(*http.Client) Exchange{
		func(client *http.Client) Exchange {
			b := fakeBinance(t, `[{"walletName": "Spot", "balance": "100", "assetBalances": [{"asset": "USDT", "free": "100"}]}]`, nil, nil, "[]", "[]")
			b.client = client
			return b
		},
		func(client *http.Client) Exchange {
			g := fakeBitget(t, nil, nil)
			g.client = client
			return g
		},
		func(client *http.Client) Exchange {
			m := fakeMAX(t, `[{"currency": "btc", "balance": "1"}]`)
			m.client = client
			return m
		},
	}
	read := func(ctx context.Context, e Exchange) error {
		if _, err := e.Fetch(ctx); err != nil {
			return err
		}
		to := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		_, err := e.Movements(ctx, to.Add(-HistorySpan), to)
		return err
	}
	failures := map[string]answering{
		"unreachable":     {err: errors.New("connection refused")},
		"timed out":       {err: context.DeadlineExceeded},
		"500":             {status: http.StatusInternalServerError, body: `[]`},
		"200, a page":     {status: http.StatusOK, body: `<html><title>Maintenance</title></html>`},
		"200, nothing":    {status: http.StatusOK},
		"200, null":       {status: http.StatusOK, body: "null\n"},
		"200, a refusal":  {status: http.StatusOK, body: `{"code": "-1003", "msg": "Too many requests"}`},
		"200, cut short":  {status: http.StatusOK, body: `[{"coin": "BT`},
		"200, no success": {status: http.StatusOK, body: `{"success": false, "code": "100001", "message": "busy", "data": null}`},
	}
	for _, adapter := range adapters {
		var all answering
		exchange := adapter(&http.Client{Transport: &all})
		if err := read(t.Context(), exchange); err != nil {
			t.Fatalf("%s, nothing failing: %v", exchange.Institution(), err)
		}
		for _, path := range all.asked {
			for name, failure := range failures {
				failure.path = path
				if err := read(t.Context(), adapter(&http.Client{Transport: &failure})); err == nil {
					t.Errorf("%s: GET %s: %s: read as an answer. Every call succeeds or the fetch is an error (Exchange)", exchange.Institution(), path, name)
				}
			}
		}
	}
}

func TestAnExchangeThatListsNoWalletsFailsAndOneThatListsThemEmptyDoesNot(t *testing.T) {
	for _, c := range []struct {
		listing func(wallets string) Exchange
		emptied string
	}{
		{func(wallets string) Exchange { return fakeBinance(t, wallets, nil, nil, "[]", "[]") }, `[{"walletName": "Spot", "balance": "0"}]`},
		{func(wallets string) Exchange {
			g := fakeBitget(t, nil, nil)
			g.client = &http.Client{Transport: &answering{
				path: "/api/v2/account/all-account-balance", status: http.StatusOK, body: `{"code": "00000", "data": ` + wallets + `}`,
			}}
			return g
		}, `[{"accountType": "futures", "usdtBalance": "0"}]`},
		{func(wallets string) Exchange { return fakeMAX(t, wallets) }, `[{"currency": "btc", "balance": "0"}]`},
	} {
		none := c.listing(`[]`)
		if snapshot, err := none.Fetch(t.Context()); err == nil {
			t.Errorf("%s: no wallets read as %+v: every coin sold", none.Institution(), snapshot)
		}
		if snapshot, err := c.listing(c.emptied).Fetch(t.Context()); err != nil || len(snapshot.Holdings) != 0 {
			t.Errorf("%s: an emptied account = %+v, %v", none.Institution(), snapshot, err)
		}
	}
}
