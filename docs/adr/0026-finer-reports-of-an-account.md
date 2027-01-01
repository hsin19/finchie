# ADR 0026: Finer reports of an account

## Decision

Finchie reads Shin Kong Securities' daily trade reports (`證券帳務回報通知`) in place of its monthly statement (ADR 0017). ADR 0017 left them out while the owner wanted no day-by-day updates, taking them for notices of trades alone; each also prints the account's whole holdings. What this ADR settles is how a finer report of an account takes over from a coarser one: as which parser, and which of the two stands over the days both cover.

### The daily report

| Part                      |                                                                                                                                                                                                                                                                                                 |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| E-mail                    | From `ebill.sk88.com.tw` (`SKSED@`; the monthly statement comes from `SKSEM@`), subject `新光證券2026/11/20證券帳務回報通知`, sent the evening of each trading day with trades. The PDF (`RKDSTXBILL20261120.pdf`) opens with the national ID, letters upper case, like the monthly statement's |
| Header                    | `以下是 2026 年 11 月 20 日的綜合證券帳務回報通知 交割日期：2026 年 11 月 24 日`: the trading day, in the Gregorian calendar, and the day it settles                                                                                                                                            |
| Trades (`交易資料明細`)   | The monthly statement's columns, and each security's code (`股票`) and currency (`幣別`). Every margin and short-selling column prints, as 0 for a cash trade. Categories read `現買` and `現賣`. The totals row is `台幣合計`                                                                  |
| Holdings (`庫存資料明細`) | Headed with the day (`庫存資料明細 115/11/20`, Minguo): the whole account at that day's end, each security with its code                                                                                                                                                                        |

A report is one statement: its period and its closing date are the trading day, its trades are lines, its holdings balances on that day, each column of `台幣合計` a check. Units stay names: the reports spell them as the monthly statements do, so their holdings join the ones already stored. Codes and the settlement day are not kept. Nothing uses them yet, and a re-parse reads them once something does, such as the link between a day's trades and its settlement line (ADR 0017).

A report arrives the evening of its trades, not a few days into the next month. Each prints the whole holdings, so continuity is checked every trading day, and a report that never arrives shows as a gap at the next.

### A new parser, and the old one stays

- Each kind of e-mail has its parser (ADR 0014), so the daily report has its own, `skis.daily`. Both parsers read the two tables with the same code.
- `skis.securities` stays and reads any monthly statement that arrives. A parser change reaches stored statements by re-parsing them (as ADR 0019 and ADR 0020 did), and the real-statement test keeps them.
- The Gmail filter no longer forwards the monthly statement. A parser can stay out of the filter (`forwarded = False`) and still read what is uploaded.

### A statement's period is the days it lists every line of

A statement says the last day it lists every line of (`period_end`), apart from its closing date, the day its closing balances are as of. They differ for one statement so far: the monthly statement's trades end with the month, while its holdings print a few days into the next (ADR 0017). ADR 0021's contract had one date for both. Unset, the period ends on the closing date.

### Which stands: the one sent later

Of two statements of an account that cover the same days, the one whose e-mail the bank sent later stands over them: it has seen everything the other had, and any correction since. Every document is an e-mail (ADR 0014); the parser reports when it was sent (`sent_at`, from its Date header, the original's when forwarded), and `statements` keeps it.

- Over the days two statements share (ADR 0013), only the lines and balances of the one sent later stand. A monthly statement, sent days after its month, stands over its month's daily reports; the reports of the days after its month, which its holdings count, stand beside it.
- Securities statements now share days as deposit exports do. A deposit export may list some of an account's currencies, and stands over another only in those; a securities statement lists the whole account, so it stands over another's every security. A report's holding of a security the monthly statement lists nothing of, held through the month and sold before the holdings date, goes with the rest; left, the report would still count as listing the account, and every security it no longer listed would be put at 0 on its day. For the same reason a monthly statement's holdings must be dated after its month, as they always have been, and the parser refuses one that is not: on the month's last day, a report standing over that day would take them and leave the statement its lines alone.
- A statement sent again (the same accounts, period start, and closing date: a duplicate, ADR 0005) takes over from the copy stored before when sent later. It is stored under the statement's id, and the earlier copy's document becomes its duplicate, as do that one's own duplicates. The same e-mail forwarded says the same moment (an inline forward, to the minute), so whichever holds it, the statement is the same.
- Where the sent time does not decide (an e-mail without a Date header, a statement stored before it was kept and not parsed since, two sent the same moment), the rule before stands: the one whose period ends later, since an export's last day may have been taken before that day ended; of two ending the same day, the one closing later; then the later document. A statement that does not say when it was sent counts as sent before every one that does. Each step compares the two alone, so whatever order statements are stored in, the same ones stand.
- The days two statements share are those of their periods (`period_start` to `period_end`); for deposit statements nothing changes, since their periods end on their closing dates.

## Alternatives considered

- **Change the monthly statement's parser into the daily report's.** The monthly statements stored could no longer be re-parsed.
- **One parser claiming both e-mails.** A claim is one subject (every term in it), and the Gmail filter is generated from the claims.
- **A cut-over date**: the monthly statement's parser refuses months from then on, the daily report's parser refuses days before it. No change to the backend, but a date in the code, a filter to change before the next monthly statement arrives, and a daily report that never arrives found and uploaded by hand.
- **Closing the monthly statement on the month's last day**, one date for both. A securities statement's holdings are the whole account, and the backend places a 0 on its closing date for every security it does not list. A security sold out in the first days of the next month would be at 0 on the month's last day, while still held.
- **The shorter period stands**, a daily report over its month's statement. As good for securities, but a second rule beside deposits' for no gain.
- **The period ending later stands** (ADR 0013's rule, now kept for where the sent time does not decide). A monthly statement and the report of its month's last day end the same day, and a statement sent again or exported again to correct days already stored would lose to the copy it corrects.
- **The sent time compared only where both statements have one**, the periods otherwise. Not one order: a statement sent later could lose to one without a time that loses to a third sent earlier than the first, and which stand would depend on the order they are stored in.
- **The later upload stands.** The order the owner uploads in, backfilling old e-mails, is not the order the bank sent them in.
- **Keep reading only the monthly statement** (ADR 0017). A month late, and its holdings count days whose trades only the next statement lists (`docs/known-issues.md`).

## Consequences

- `finchie.parser.v2`'s `Statement` gains `period_end`, and `statements` a column for it, empty when the period ends on the closing date. Migration 00032 sets it for the securities statements stored before, each a month's, to the month's last day.
- The parser gains `skis.daily`; `skis.securities` reports `period_end` and stays out of the Gmail filter.
- `ParseDocumentResponse` gains `sent_at`, and `statements` a column for it (migration 00033). `cathay.deposit`'s version is bumped, so its exports, the deposit statements that share days, are parsed again and get theirs; the monthly securities statements are parsed again with `skis.securities`'s new version. Other statements get theirs when next parsed, and until then count as sent before any that has one.
- Card bills too: a bill sent again later takes over from the copy stored before.
- The owner imports the regenerated Gmail filter once, deleting the previous one, and uploads the daily reports since 2026-12-01. Earlier ones may come too: a monthly statement stands over them.
- With the daily reports read, a monthly statement shows the gap of `docs/known-issues.md` only when the reports of the days after its month are missing.
- Notes in ADRs 0005, 0013, 0014, 0017, and 0021 next to the sentences this changes.
