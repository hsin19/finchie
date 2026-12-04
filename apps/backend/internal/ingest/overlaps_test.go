package ingest

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hsin19/finchie/apps/backend/internal/domain"
	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
	pt "github.com/hsin19/finchie/apps/backend/internal/parsertest"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

func TestKeepsTheStatementSentLaterThenTheOneEndingLater(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	sent := func(month time.Month, d int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: day(month, d), Valid: true}
	}
	july := span{id: 1, documentID: 1, start: day(7, 1), end: day(7, 31), closing: day(8, 4), sent: sent(8, 6)}
	for name, c := range map[string]struct {
		a, b span
		want bool
	}{
		"sent later, though ending earlier":             {span{id: 2, documentID: 2, end: day(7, 15), sent: sent(8, 10)}, july, true},
		"sent earlier, though ending later":             {span{id: 2, documentID: 2, end: day(8, 3), sent: sent(8, 3)}, july, false},
		"not saying when it was sent, to one that does": {span{id: 2, documentID: 2, end: day(8, 3)}, july, false},
		"sent the same moment, ending later":            {span{id: 2, documentID: 2, end: day(8, 3), sent: july.sent}, july, true},
		"neither saying, the same end, closing later": {
			span{id: 2, documentID: 2, end: day(7, 31), closing: day(8, 4)}, span{id: 3, documentID: 3, end: day(7, 31), closing: day(7, 31)}, true,
		},
		"neither saying, the same end and closing, a later document": {
			span{id: 2, documentID: 3, end: day(7, 31), closing: day(7, 31)}, span{id: 3, documentID: 2, end: day(7, 31), closing: day(7, 31)}, true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := keeps(c.a, c.b); got != c.want {
				t.Fatalf("keeps = %v, want %v", got, c.want)
			}
			if got := keeps(c.b, c.a); got == c.want {
				t.Fatalf("keeps the other way round = %v, want %v", got, !c.want)
			}
		})
	}
}

// storeSent stores a deposit statement whose e-mail the bank sent at that moment of 2026, in Taipei.
func storeSent(t *testing.T, pool *pgxpool.Pool, name string, statement *parserv2.Statement, month time.Month, day, hour int) int64 {
	t.Helper()
	id := addDocument(t, pool, name)
	response := pt.Response("cathay.deposit", statement)
	response.SentAt = timestamppb.New(time.Date(2026, month, day, hour, 0, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60)))
	if err := NewWorker(pool, &fakeParser{response: response}, time.Minute).Work(t.Context(), job(id, 1, 6)); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAnExportSentLaterStandsOverTheDaysItSharesThoughItEndsEarlier(t *testing.T) {
	// May to October exported again after June to November: its lines, marked 舊 in the fixtures as the
	// export closing earlier, stand over every day it covers; November stays the other's.
	wantLines := "2026-05-19 五月卡款 -500; 2026-06-19 六月轉入(舊) 1000; 2026-10-29 十月轉出(舊) -200; 2026-11-19 十一月薪資 3000"
	wantBalances := "2026-05-18 10000; 2026-10-29 10300; 2026-11-19 13300"
	for name, order := range map[string][]string{
		"sent order":  {"jun-nov.eml", "may-oct.eml"},
		"other order": {"may-oct.eml", "jun-nov.eml"},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			for _, file := range order {
				if file == "jun-nov.eml" {
					storeSent(t, pool, file, juneToNovember(), 11, 20, 9)
				} else {
					storeSent(t, pool, file, mayToOctober(), 11, 25, 9)
				}
			}
			checkLedger(t, pool, wantLines, wantBalances)
		})
	}
}

func TestAStatementSentAgainLaterTakesOverFromTheEarlierCopyWhicheverIsStoredFirst(t *testing.T) {
	corrected := func() *parserv2.Statement {
		s := mayToOctober()
		s.Accounts[0].Lines[2].Description = "十月轉出(更正)"
		return s
	}
	wantLines := "2026-05-19 五月卡款 -500; 2026-06-19 六月轉入(舊) 1000; 2026-10-29 十月轉出(更正) -200"
	wantBalances := "2026-05-18 10000; 2026-10-29 10300"
	for name, order := range map[string][]string{
		"sent order":  {"first.eml", "forwarded.eml", "again.eml"},
		"other order": {"again.eml", "first.eml", "forwarded.eml"},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			ids := map[string]int64{}
			var statementID int64
			for _, file := range order {
				if file == "again.eml" {
					ids[file] = storeSent(t, pool, file, corrected(), 10, 31, 9)
				} else {
					// The first e-mail, and the same one forwarded.
					ids[file] = storeSent(t, pool, file, mayToOctober(), 10, 30, 9)
				}
				if statementID == 0 {
					statementID = statementOf(t, pool, ids[file])
				}
			}
			again := ids["again.eml"]
			if got := document(t, pool, again).Status; got != domain.Parsed {
				t.Fatalf("again.eml = %s, want parsed", got)
			}
			for _, file := range []string{"first.eml", "forwarded.eml"} {
				if doc := document(t, pool, ids[file]); doc.Status != domain.Duplicate || doc.DuplicateOf == nil || *doc.DuplicateOf != again {
					t.Fatalf("%s = %s of %v, want a duplicate of %d", file, doc.Status, doc.DuplicateOf, again)
				}
			}
			// Taken over, the statement keeps the id it was first stored under.
			if got := statementOf(t, pool, again); got != statementID || countRows(t, pool, "statements") != 1 {
				t.Fatalf("statement %d of %d, want the only one, %d", got, countRows(t, pool, "statements"), statementID)
			}
			checkLedger(t, pool, wantLines, wantBalances)
		})
	}
}
