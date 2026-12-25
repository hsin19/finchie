package exchanges

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MAX (MaiCoin) holds coins in its spot wallet. It prints no total of its own, so its valuation is the
// wallet at MAX's own markets in NT$, as InTheGreenYet worked it out. Money comes and goes in NT$, through
// a virtual account at a bank of MAX's.
type MAX struct {
	api
	accessKey, secretKey string
}

func NewMAX(accessKey, secretKey string, client *http.Client) *MAX {
	return &MAX{api{"max", "https://max-api.maicoin.com", client}, accessKey, secretKey}
}

func (m *MAX) Fetch(ctx context.Context) (Snapshot, error) {
	var accounts []struct {
		Currency string  `json:"currency"`
		Balance  decimal `json:"balance"`
		Locked   decimal `json:"locked"`
		Staked   decimal `json:"staked"`
	}
	if err := m.signed(ctx, "/api/v3/wallet/spot/accounts", nil, &accounts); err != nil {
		return Snapshot{}, err
	}
	if len(accounts) == 0 {
		return Snapshot{}, m.noWallets()
	}
	prices, err := m.prices(ctx)
	if err != nil {
		return Snapshot{}, err
	}

	var snapshot Snapshot
	worth, priced := new(big.Rat), true
	for _, a := range accounts {
		amount, err := sum(a.Balance, a.Locked, a.Staked)
		if err != nil {
			return Snapshot{}, fmt.Errorf("max %s: %w", a.Currency, err)
		}
		if amount.Sign() == 0 {
			continue
		}
		snapshot.add(a.Currency, amount)
		price, ok := maxPrice(prices, strings.ToLower(a.Currency))
		if !ok {
			// Leaving it out would understate the whole; better no valuation than a wrong one.
			priced = false
			continue
		}
		worth.Add(worth, new(big.Rat).Mul(amount, price))
		snapshot.price(a.Currency, "TWD", price)
	}
	if priced {
		snapshot.Valuation = &Value{Unit: "TWD", Amount: worth}
	}
	return snapshot, nil
}

// maxMovement is a deposit or a withdrawal.
type maxMovement struct {
	UUID        string  `json:"uuid"`
	Currency    string  `json:"currency"`
	Amount      decimal `json:"amount"`
	Fee         decimal `json:"fee"`
	FeeCurrency string  `json:"fee_currency"`
	// A deposit of NT$'s: the virtual account the money was sent to.
	ToAddress string `json:"to_address"`
	TxID      string `json:"txid"`
	CreatedAt int64  `json:"created_at"`
	State     string `json:"state"`
}

// maxHistory is how many of each MAX lists at once: far more than a month of a person's.
const maxHistory = 1000

// Movements are MAX's deposits and withdrawals created in the span, NT$ and coins alike, oldest first.
func (m *MAX) Movements(ctx context.Context, from, to time.Time) ([]Movement, error) {
	params := map[string]any{"order": "asc", "timestamp": from.UnixMilli(), "limit": maxHistory}
	var deposits, withdrawals []maxMovement
	if err := m.signed(ctx, "/api/v3/deposits", params, &deposits); err != nil {
		return nil, err
	}
	if err := m.signed(ctx, "/api/v3/withdrawals", params, &withdrawals); err != nil {
		return nil, err
	}
	var moves movements
	for i, r := range append(deposits, withdrawals...) {
		at, deposit := time.UnixMilli(r.CreatedAt), i < len(deposits)
		// Left out when MAX gave up on it; pending until it is done.
		if at.Before(from) || !at.Before(to) || slices.Contains([]string{"failed", "canceled", "cancelled", "rejected"}, r.State) {
			continue
		}
		move := Movement{
			ID: "withdrawal/" + r.UUID, At: at, Unit: strings.ToUpper(r.Currency), FeeUnit: strings.ToUpper(r.FeeCurrency), TxID: r.TxID, Pending: r.State != "done",
		}
		label, fee := "max withdrawal "+r.UUID, r.Fee
		if deposit {
			move.ID, move.FeeUnit, label, fee = "deposit/"+r.UUID, "", "max deposit "+r.UUID, ""
		}
		if strings.EqualFold(r.Currency, "twd") {
			move.TxID = ""
			if deposit {
				move.Memo = r.ToAddress
			}
		}
		if err := moves.add(label, move, r.Amount, fee, !deposit); err != nil {
			return nil, err
		}
	}
	return moves, nil
}

// maxPrice is a coin's price in NT$: its TWD market, else its USDT market at USDT's.
func maxPrice(prices map[string]*big.Rat, coin string) (*big.Rat, bool) {
	if coin == "twd" {
		return big.NewRat(1, 1), true
	}
	if p, ok := prices[coin+"twd"]; ok {
		return p, true
	}
	inUSDT, ok := prices[coin+"usdt"]
	usdt, okUSDT := prices["usdttwd"]
	if !ok || !okUSDT {
		return nil, false
	}
	return new(big.Rat).Mul(inUSDT, usdt), true
}

// prices are every market's last price, from the public v2 tickers: v3 wants the markets named.
func (m *MAX) prices(ctx context.Context) (map[string]*big.Rat, error) {
	var tickers map[string]struct {
		Last decimal `json:"last"`
	}
	if err := m.get(ctx, "tickers", "/api/v2/tickers", nil, &tickers); err != nil {
		return nil, err
	}
	prices := make(map[string]*big.Rat, len(tickers))
	for market, t := range tickers {
		last, err := quantity(t.Last)
		if err != nil || last.Sign() <= 0 {
			continue // a market that has not traded prices nothing
		}
		prices[market] = last
	}
	return prices, nil
}

// signed sends a GET to a private endpoint. MAX signs the base64 of a JSON payload carrying the path, a
// nonce, and the query's parameters, and wants the signature in hex.
func (m *MAX) signed(ctx context.Context, path string, params map[string]any, into any) error {
	nonce := time.Now().UnixMilli()
	body := map[string]any{"nonce": nonce, "path": path}
	query := url.Values{"nonce": {strconv.FormatInt(nonce, 10)}}
	for name, value := range params {
		body[name] = value
		query.Set(name, fmt.Sprint(value))
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("max payload: %w", err)
	}
	payload := base64.StdEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(m.secretKey))
	mac.Write([]byte(payload))
	return m.get(ctx, path, path+"?"+query.Encode(), map[string]string{
		"X-MAX-ACCESSKEY": m.accessKey, "X-MAX-PAYLOAD": payload, "X-MAX-SIGNATURE": hex.EncodeToString(mac.Sum(nil)),
	}, into)
}
