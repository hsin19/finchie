package ingest

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
)

// Statements of an account can share days: deposit exports the owner picks the dates of, such as
// Cathay's e-passbook (ADR 0013), and a securities account's monthly statement and its daily reports
// (ADR 0026). Over the shared days only one statement's lines and balances stand, so nothing is counted
// twice and the owner never has to pick dates that do not overlap.

// span is a statement's period, its place among those it may overlap: from its first day to the last it
// lists every line of, which a monthly securities statement closes days after (ADR 0026), and when it was
// sent.
type span struct {
	id, documentID      int64
	start, end, closing time.Time
	sent                pgtype.Timestamptz
}

// keeps reports whether a's lines and balances stand over the days it shares with b: the statement sent
// later, which has seen what the other had and any correction since (ADR 0026). Where neither says when it
// was sent, or both say the same, the one whose period ends later, since an export's last day may have
// been taken before that day ended; of two ending the same day, the one closing later, as a monthly
// securities statement does after the report of its month's last day; then the later document. None
// depends on the order the statements are stored in, so storing or re-parsing them in any order gives the
// same lines.
func keeps(a, b span) bool {
	return cmp.Or(compareSent(a.sent, b.sent), a.end.Compare(b.end), a.closing.Compare(b.closing),
		cmp.Compare(a.documentID, b.documentID)) > 0
}

// compareSent orders two statements by when they were sent, one that does not say first: an e-mail
// without a Date header, or a statement stored before its time was kept and not parsed again since.
func compareSent(a, b pgtype.Timestamptz) int {
	switch {
	case a.Valid && b.Valid:
		return a.Time.Compare(b.Time)
	case a.Valid:
		return 1
	case b.Valid:
		return -1
	}
	return 0
}

// trimOverlaps works out, for the account in the unit, or in every unit when none is given, every pair
// the stored statement makes with another that shares days with it, and removes the lines and balances of
// whichever does not keep them.
func trimOverlaps(ctx context.Context, queries *dbq.Queries, this span, accountID int64, unitID *int64) error {
	others, err := queries.OverlappingStatements(ctx, dbq.OverlappingStatementsParams{
		StatementID: this.id, AccountID: accountID, UnitID: unitID,
	})
	if err != nil {
		return fmt.Errorf("overlapping statements: %w", err)
	}
	for _, o := range others {
		keeper, other := this, span{
			id: o.ID, documentID: o.DocumentID, start: o.PeriodStart.Time, end: o.PeriodEnd.Time, closing: o.ClosingDate.Time, sent: o.SentAt,
		}
		if keeps(other, this) {
			keeper, other = other, this
		}
		from, to := pgtype.Date{Time: keeper.start, Valid: true}, pgtype.Date{Time: keeper.end, Valid: true}
		if err := queries.TrimStatementLines(ctx, dbq.TrimStatementLinesParams{
			StatementID: other.id, AccountID: accountID, UnitID: unitID, FromDate: from, ToDate: to,
		}); err != nil {
			return fmt.Errorf("trim lines: %w", err)
		}
		if err := queries.TrimStatementBalances(ctx, dbq.TrimStatementBalancesParams{
			StatementID: other.id, AccountID: accountID, UnitID: unitID, FromDate: from, ToDate: to, KeeperID: keeper.id,
		}); err != nil {
			return fmt.Errorf("trim balances: %w", err)
		}
	}
	return nil
}
