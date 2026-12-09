package ingest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/genproto/googleapis/type/decimal"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/domain"
	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	"github.com/hsin19/finchie/apps/backend/internal/ledger"
)

// ErrInvalidResponse means the parser returned something that breaks the contract; retrying won't help.
var ErrInvalidResponse = errors.New("invalid parser response")

// stored is a statement of any kind, converted and ready to store.
type stored struct {
	statement dbq.InsertStatementParams
	accounts  []storedAccount
	// A securities statement's trades' money, by line number (ADR 0017).
	trades dbq.InsertTradesParams
	// Every figure it prints that its lines are checked against (ADR 0021).
	checks dbq.InsertStatementChecksParams
}

// storedAccount is what the statement reports of one account; ids are filled in when stored.
type storedAccount struct {
	account  dbq.UpsertAccountParams
	lines    []storedLine
	balances []storedBalance
	// What will lapse of a points account's units, and how its programs' points lapse (ADR 0019).
	expiries   []storedExpiry
	lapseRules []storedLapseRule
}

// The rows a statement reports of an account, each with its unit's symbol until the unit is found when
// stored.
type (
	storedLine struct {
		unit string
		dbq.InsertTransactionsParams
	}
	storedBalance struct {
		unit string
		dbq.InsertBalanceParams
	}
	storedExpiry struct {
		unit string
		dbq.InsertExpiryParams
	}
	storedLapseRule struct {
		unit string
		rule domain.LapseRule
	}
)

// params are the rule as its unit keeps it.
func (r storedLapseRule) params(unitID int64) dbq.SetLapseRuleParams {
	short := func(n int) *int16 {
		if n == 0 {
			return nil
		}
		v := int16(n) //nolint:gosec // within range: lapseRule checks it
		return &v
	}
	return dbq.SetLapseRuleParams{
		ID: unitID, Months: short(r.rule.MonthsAfterClosing), PurgeMonth: short(r.rule.PurgeLastMonth), PurgeYears: short(r.rule.PurgeYears),
	}
}

// unitIDs finds, or creates, the units of everything an account reports (ADR 0020).
func (a storedAccount) unitIDs(ctx context.Context, queries *dbq.Queries) (map[string]int64, error) {
	var symbols []string
	for _, l := range a.lines {
		symbols = append(symbols, l.unit)
	}
	for _, b := range a.balances {
		symbols = append(symbols, b.unit)
	}
	for _, e := range a.expiries {
		symbols = append(symbols, e.unit)
	}
	for _, r := range a.lapseRules {
		symbols = append(symbols, r.unit)
	}
	return ledger.Units(ctx, queries, a.account.Kind.UnitKind(), symbols...)
}

// unitID is the unit of a symbol the account reports, among its units.
func (a storedAccount) unitID(units map[string]int64, symbol string) int64 {
	return units[domain.Symbol(a.account.Kind.UnitKind(), symbol)]
}

// balanceUnits are the units the account reports a balance in, each once, in order.
func (a storedAccount) balanceUnits() []string {
	var units []string
	for _, b := range a.balances {
		if !slices.Contains(units, b.unit) {
			units = append(units, b.unit)
		}
	}
	return units
}

// Store replaces everything previously derived from the document with the parser's result, in one
// transaction, and returns the document's new status: the statement unless another document holds it,
// what the statement's kind derives from it, and every link worked out again.
func Store(ctx context.Context, pool *pgxpool.Pool, documentID int64, instance string, response *parserv2.ParseDocumentResponse) (domain.DocumentStatus, error) {
	result, err := convertResponse(documentID, response)
	if err != nil {
		return "", err
	}
	finish := dbq.FinishDocumentParams{
		ID:             documentID,
		ParserInstance: optionalString(instance),
		Parser:         &response.Parser,
		ParserVersion:  &response.ParserVersion,
		Warnings:       append([]string{}, response.GetWarnings()...),
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := dbq.New(tx)
		// Before replace deletes what this document reported last time, which a re-parse brings again.
		newest, err := queries.NewestStatementBalances(ctx)
		if err != nil {
			return fmt.Errorf("newest balances: %w", err)
		}
		holder, err := replace(ctx, queries, documentID, &result.statement)
		if err != nil {
			return err
		}
		if holder != nil {
			// Another document already holds this statement (an e-mail and the same one forwarded).
			finish.Status, finish.DuplicateOf = domain.Duplicate, holder
		} else {
			if err := insert(ctx, queries, result); err != nil {
				return err
			}
			if err := spendCheckAgain(ctx, queries, newest); err != nil {
				return err
			}
			finish.Status = domain.Outcome(result.statement.Balanced)
		}
		// Its lines, or the ones it had before, may be parents or children of lines on other statements.
		if _, err := ledger.Relink(ctx, queries); err != nil {
			return err
		}
		return queries.FinishDocument(ctx, finish)
	})
	if err != nil {
		return "", fmt.Errorf("store parse result: %w", err)
	}
	return finish.Status, nil
}

// spendCheckAgain clears the owner's day to look again at each account the statement just stored brought a
// newer balance of than `before`.
func spendCheckAgain(ctx context.Context, queries *dbq.Queries, before []dbq.NewestStatementBalancesRow) error {
	params := dbq.SpendCheckAgainParams{AccountIds: make([]int64, 0, len(before)), Newest: make([]pgtype.Date, 0, len(before))}
	for _, b := range before {
		params.AccountIds = append(params.AccountIds, b.AccountID)
		params.Newest = append(params.Newest, b.Newest)
	}
	if err := queries.SpendCheckAgain(ctx, params); err != nil {
		return fmt.Errorf("spend check-again days: %w", err)
	}
	return nil
}

// replace deletes what the document derived before and, when another document already holds the same
// statement and this one's e-mail was not sent later, returns that document. A re-parse keeps the
// statement's id, and so does a statement taken over: its page and the links to it stay where they were.
func replace(ctx context.Context, queries *dbq.Queries, documentID int64, statement *dbq.InsertStatementParams) (*int64, error) {
	// Before deleting anything: relinking (in Store, and in a statement stored at the same time) updates
	// every linked line, so taking the lock only then would let each side hold rows the other waits for.
	if err := queries.LockLinks(ctx); err != nil {
		return nil, fmt.Errorf("lock links: %w", err)
	}
	previous, err := queries.DeleteStatementsForDocument(ctx, documentID)
	if err != nil {
		return nil, fmt.Errorf("delete statements: %w", err)
	}
	if len(previous) > 0 {
		statement.ID = &previous[0]
	}
	existing, err := queries.FindStatementByKey(ctx, dbq.FindStatementByKeyParams{
		Institution:    statement.Institution,
		Kind:           statement.Kind,
		AccountNumbers: statement.AccountNumbers,
		PeriodStart:    statement.PeriodStart,
		ClosingDate:    statement.ClosingDate,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("find statement: %w", err)
	case compareSent(statement.SentAt, existing.SentAt) <= 0:
		return &existing.DocumentID, nil
	}
	// Its e-mail was sent later, so it may carry a correction: it takes the statement over, as it would the
	// days two statements share (ADR 0026), keeping its id unless it had one of its own. The document that
	// held it becomes its duplicate, with those that were that one's.
	if _, err := queries.DeleteStatementsForDocument(ctx, existing.DocumentID); err != nil {
		return nil, fmt.Errorf("delete the statement taken over: %w", err)
	}
	if statement.ID == nil {
		statement.ID = &existing.ID
	}
	if err := queries.HandOverStatement(ctx, dbq.HandOverStatementParams{DocumentID: existing.DocumentID, Holder: documentID}); err != nil {
		return nil, fmt.Errorf("hand over statement: %w", err)
	}
	return nil, nil
}

// insert stores the statement and what it reports of each account, then what its kind derives from them.
func insert(ctx context.Context, queries *dbq.Queries, result stored) error {
	statementID, err := queries.InsertStatement(ctx, result.statement)
	if err != nil {
		return fmt.Errorf("insert statement: %w", err)
	}
	if len(result.checks.Names) > 0 {
		checks := result.checks
		checks.StatementID = statementID
		if err := queries.InsertStatementChecks(ctx, checks); err != nil {
			return fmt.Errorf("insert checks: %w", err)
		}
	}
	var lines []dbq.InsertTransactionsParams
	found := make([]foundAccount, 0, len(result.accounts))
	for _, reported := range result.accounts {
		// Found, or created the first time a statement reports it (ADR 0013); likewise its units (ADR 0020).
		accountID, err := queries.UpsertAccount(ctx, reported.account)
		if err != nil {
			return fmt.Errorf("find account: %w", err)
		}
		units, err := reported.unitIDs(ctx, queries)
		if err != nil {
			return err
		}
		found = append(found, foundAccount{storedAccount: reported, id: accountID, units: units})
		for _, line := range reported.lines {
			line.StatementID, line.AccountID, line.UnitID = &statementID, accountID, reported.unitID(units, line.unit)
			lines = append(lines, line.InsertTransactionsParams)
		}
		for _, balance := range reported.balances {
			balance.StatementID, balance.AccountID, balance.UnitID = statementID, accountID, reported.unitID(units, balance.unit)
			if err := queries.InsertBalance(ctx, balance.InsertBalanceParams); err != nil {
				return fmt.Errorf("record balance: %w", err)
			}
		}
		for _, expiry := range reported.expiries {
			expiry.StatementID, expiry.AccountID, expiry.UnitID = statementID, accountID, reported.unitID(units, expiry.unit)
			if err := queries.InsertExpiry(ctx, expiry.InsertExpiryParams); err != nil {
				return fmt.Errorf("record expiry: %w", err)
			}
		}
		for _, lapse := range reported.lapseRules {
			if err := queries.SetLapseRule(ctx, lapse.params(reported.unitID(units, lapse.unit))); err != nil {
				return fmt.Errorf("record lapse rule: %w", err)
			}
		}
	}
	if _, err := queries.InsertTransactions(ctx, lines); err != nil {
		return fmt.Errorf("insert lines: %w", err)
	}

	this := span{
		id: statementID, documentID: result.statement.DocumentID,
		start: result.statement.PeriodStart.Time, end: periodEnd(result.statement).Time, closing: result.statement.ClosingDate.Time,
		sent: result.statement.SentAt,
	}
	switch result.statement.Kind {
	case domain.Deposit:
		// An export may list some of an account's currencies: each stands over the others' in its own.
		for _, account := range found {
			for _, unit := range account.balanceUnits() {
				if err := trimOverlaps(ctx, queries, this, account.id, new(account.unitID(account.units, unit))); err != nil {
					return err
				}
			}
		}
	case domain.Securities:
		// Each lists the whole account, so one stands over another's every security, even one it lists
		// nothing of (ADR 0026). Before the holdings are worked out: a report another stands over has none.
		for _, account := range found {
			if err := trimOverlaps(ctx, queries, this, account.id, nil); err != nil {
				return err
			}
		}
		return storeHoldings(ctx, queries, statementID, result.trades, found)
	}
	return nil
}

// storeHoldings adds a securities statement's trades' money, then works out again which securities
// each of its accounts held none of on each statement's day: a statement's holdings are the whole
// account, so what it does not list is at 0 (ADR 0017). Like links, derived from everything stored,
// since statements arrive in any order.
func storeHoldings(ctx context.Context, queries *dbq.Queries, statementID int64, trades dbq.InsertTradesParams, accounts []foundAccount) error {
	if len(trades.LineNos) > 0 {
		trades.StatementID = statementID
		if err := queries.InsertTrades(ctx, trades); err != nil {
			return fmt.Errorf("store trades: %w", err)
		}
	}
	for _, account := range accounts {
		if err := queries.ClearEmptyHoldings(ctx, account.id); err != nil {
			return fmt.Errorf("clear empty holdings: %w", err)
		}
		if err := queries.ImplyEmptyHoldings(ctx, account.id); err != nil {
			return fmt.Errorf("imply empty holdings: %w", err)
		}
	}
	return nil
}

// periodEnd is the last day the statement lists every line of: its closing date unless it says otherwise
// (ADR 0026).
func periodEnd(statement dbq.InsertStatementParams) pgtype.Date {
	if statement.PeriodEnd.Valid {
		return statement.PeriodEnd
	}
	return statement.ClosingDate
}

// foundAccount is what a statement reports of an account, with the account and its units found.
type foundAccount struct {
	storedAccount
	id    int64
	units map[string]int64
}

func requiredDate(d *date.Date, field string, errs []error) (pgtype.Date, []error) {
	value, err := optionalDate(d)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", field, err))
	} else if !value.Valid {
		errs = append(errs, fmt.Errorf("%s is missing", field))
	}
	return value, errs
}

// optionalDate takes an unset or all-zero date as none. Anything else must be a whole calendar date
// within google.type.Date's years: time.Date would quietly roll 2026-02-30 over into March, and a
// missing month or day into the one before.
func optionalDate(d *date.Date) (pgtype.Date, error) {
	year, month, day := int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay())
	if year == 0 && month == 0 && day == 0 {
		return pgtype.Date{}, nil
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if year < 1 || year > 9999 || t.Month() != month || t.Day() != day {
		return pgtype.Date{}, fmt.Errorf("%04d-%02d-%02d is not a date", year, month, day)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func requiredNumeric(d *decimal.Decimal, field string, errs []error) (pgtype.Numeric, []error) {
	value, err := numeric(d)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", field, err))
	} else if !value.Valid {
		errs = append(errs, fmt.Errorf("%s is missing", field))
	}
	return value, errs
}

func numeric(d *decimal.Decimal) (pgtype.Numeric, error) {
	var value pgtype.Numeric
	if d == nil || d.GetValue() == "" {
		return value, nil
	}
	if err := value.Scan(d.GetValue()); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("decimal %q: %w", d.GetValue(), err)
	}
	// A NUMERIC column takes NaN and infinities, but no amount is one, and the API's totals add
	// amounts assuming they are finite.
	if value.NaN || value.InfinityModifier != pgtype.Finite {
		return pgtype.Numeric{}, fmt.Errorf("decimal %q is not a finite number", d.GetValue())
	}
	return value, nil
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
