package api

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/domain"
	"github.com/hsin19/finchie/apps/backend/internal/numeric"
)

// readSearch reads one search's filters from the request, once: the list takes them as they are and its
// totals and facets from them (totalsOf, kindsOf), so all apply the same filters (line_matches, migration
// 00017).
func readSearch(params SearchTransactionsParams) dbq.SearchTransactionsParams {
	f := dbq.SearchTransactionsParams{
		FromDate: date(params.From), ToDate: date(params.To), ClosingFrom: date(params.ClosingFrom), ClosingTo: date(params.ClosingTo),
		Institution: blankAsNil(params.Institution), CardLast4: blankAsNil(params.Card), Query: blankAsNil(params.Query),
		AccountID: params.Account, Overseas: deref(params.Overseas), Kinds: texts(params.Kind), Sort: string(Newest),
		// A transfer between the owner's lines is neither spent nor received (ADR 0016).
		HideTransfers: deref(params.HideTransfers),
		RowLimit:      clamp(params.Limit, defaultLimit, 0, 500), RowOffset: clamp(params.Offset, 0, 0, math.MaxInt32),
	}
	if params.AccountKind != nil && params.AccountKind.Valid() {
		f.AccountKind = ptr(string(*params.AccountKind))
	}
	if params.Sort != nil && params.Sort.Valid() {
		f.Sort = string(*params.Sort)
	}
	// Fees fold into their purchases when purchases are listed; asked for fees alone, they are rows.
	f.Fold = f.Kinds == nil || slices.Contains(f.Kinds, string(domain.Purchase))
	return f
}

func totalsOf(f dbq.SearchTransactionsParams, byMonth bool) dbq.TransactionTotalsParams {
	return dbq.TransactionTotalsParams{
		Fold: f.Fold, ByMonth: byMonth, Kinds: f.Kinds, Institution: f.Institution, CardLast4: f.CardLast4, AccountID: f.AccountID,
		FromDate: f.FromDate, ToDate: f.ToDate, ClosingFrom: f.ClosingFrom, ClosingTo: f.ClosingTo,
		Overseas: f.Overseas, AccountKind: f.AccountKind, HideTransfers: f.HideTransfers, Query: f.Query,
	}
}

// kindsOf leaves out the kind filter: the kind facet's own.
func kindsOf(f dbq.SearchTransactionsParams) dbq.KindTotalsParams {
	return dbq.KindTotalsParams{
		Institution: f.Institution, CardLast4: f.CardLast4, AccountID: f.AccountID,
		FromDate: f.FromDate, ToDate: f.ToDate, ClosingFrom: f.ClosingFrom, ClosingTo: f.ClosingTo,
		Overseas: f.Overseas, AccountKind: f.AccountKind, HideTransfers: f.HideTransfers, Query: f.Query,
	}
}

func (s *Server) SearchTransactions(ctx context.Context, request SearchTransactionsRequestObject) (SearchTransactionsResponseObject, error) {
	filter, byMonth := readSearch(request.Params), deref(request.Params.ByMonth)
	queries := dbq.New(s.pool)
	result := TransactionSearch{Items: []Transaction{}}
	if filter.RowLimit > 0 {
		rows, err := queries.SearchTransactions(ctx, filter)
		if err != nil {
			return nil, fmt.Errorf("search transactions: %w", err)
		}
		result.Items, err = mappedErr(rows, func(r dbq.SearchTransactionsRow) (Transaction, error) {
			return toTransaction(dbq.ListTransactionsRow(r))
		})
		if err != nil {
			return nil, err
		}
	}
	groups, err := queries.TransactionTotals(ctx, totalsOf(filter, byMonth))
	if err != nil {
		return nil, fmt.Errorf("total transactions: %w", err)
	}
	kinds, err := queries.KindTotals(ctx, kindsOf(filter))
	if err != nil {
		return nil, fmt.Errorf("total transactions by kind: %w", err)
	}
	summary := summarize(groups)
	result.Total, result.Sum, result.Flows = summary.total.count, numeric.String(summary.total.amount), summary.flows
	if byMonth {
		result.Months = &summary.months
	}
	result.ByKind, result.ByCard, result.ByAccount = kindTotals(kinds), summary.byCard, summary.byAccount
	return SearchTransactions200JSONResponse(result), nil
}
