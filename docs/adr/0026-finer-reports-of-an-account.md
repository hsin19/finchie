# ADR 0026: Finer reports of an account

## Decision

Finchie reads Shin Kong Securities' daily trade reports (證券帳務回報通知) in place of its monthly statement (ADR 0017). ADR 0017 left them out while the owner wanted no day-by-day updates, taking them for notices of trades alone; each also prints the account's whole holdings. What this ADR settles is how a finer report of an account takes over from a coarser one: as which parser, and which of the two stands over the days both cover.

### The daily report

| Part | |
|---|---|
| E-mail | From `ebill.sk88.com.tw` (`SKSED@`; the monthly statement comes from `SKSEM@`), subject `新光證券2026/11/20證券帳務回報通知`, sent the evening of each trading day with trades. The PDF (`RKDSTXBILL20261120.pdf`) opens with the national ID, letters upper case, like the monthly statement's |
| Header | `以下是 2026 年 11 月 20 日的綜合證券帳務回報通知 交割日期：2026 年 11 月 24 日`: the trading day, in the Gregorian calendar, and the day it settles |
| Trades (交易資料明細) | The monthly statement's columns, and each security's code (股票) and currency (幣別). Every margin and short-selling column prints, as 0 for a cash trade. Categories read 現買 and 現賣. The totals row is 台幣合計 |
| Holdings (庫存資料明細) | Headed with the day (`庫存資料明細 115/11/20`, Minguo): the whole account at that day's end, each security with its code |

A report is one statement: its period and its closing date are the trading day, its trades are lines, its holdings balances on that day, each column of 台幣合計 a check. Units stay names: the reports spell them as the monthly statements do, so their holdings join the ones already stored. Codes and the settlement day are not kept. Nothing uses them yet, and a re-parse reads them once something does, such as the link between a day's trades and its settlement line (ADR 0017).

A report arrives the evening of its trades, not a few days into the next month. Each prints the whole holdings, so continuity is checked every trading day, and a report that never arrives shows as a gap at the next.

### A new parser, and the old one stays

- Each kind of e-mail has its parser (ADR 0014), so the daily report has its own, `skis.daily`. Both parsers read the two tables with the same code.
- `skis.securities` stays and reads any monthly statement that arrives. A parser change reaches stored statements by re-parsing them (as ADR 0019 and ADR 0020 did), and the real-statement test keeps them.
- The Gmail filter no longer forwards the monthly statement. A parser can stay out of the filter (`forwarded = False`) and still read what is uploaded.

### A statement's period is the days it lists every line of

A statement says the last day it lists every line of (`period_end`), apart from its closing date, the day its closing balances are as of. They differ for one statement so far: the monthly statement's trades end with the month, while its holdings print a few days into the next (ADR 0017). ADR 0021's contract had one date for both. Unset, the period ends on the closing date.

### Overlaps: securities statements too

Two statements of a securities account that share days are treated like two deposit exports (ADR 0013): over the days both cover, only the lines and balances of the one whose period ends later stand; of two ending the same day, the one closing later's, then the later document's. A monthly statement that arrives stands over its month's daily reports, the report of its month's last day too, since it closes days after. The reports of the days after its month, which its holdings count, stand beside it. A deposit export may list some of an account's currencies, and stands over another only in those; a securities statement lists the whole account, so it stands over another's every security. A report's holding of a security the monthly statement lists nothing of, held through the month and sold before the holdings date, goes with the rest; left, the report would still count as listing the account, and every security it no longer listed would be put at 0 on its day. The days two statements share are now those of their periods (`period_start` to `period_end`); for deposit statements nothing changes, since their periods end on their closing dates.

## Alternatives considered

- **Change the monthly statement's parser into the daily report's.** The monthly statements stored could no longer be re-parsed.
- **One parser claiming both e-mails.** A claim is one subject (every term in it), and the Gmail filter is generated from the claims.
- **A cut-over date**: the monthly statement's parser refuses months from then on, the daily report's parser refuses days before it. No change to the backend, but a date in the code, a filter to change before the next monthly statement arrives, and a daily report that never arrives found and uploaded by hand.
- **Closing the monthly statement on the month's last day**, one date for both. A securities statement's holdings are the whole account, and the backend places a 0 on its closing date for every security it does not list. A security sold out in the first days of the next month would be at 0 on the month's last day, while still held.
- **The shorter period stands**, a daily report over its month's statement. As good for securities, but a second rule beside deposits' for no gain.
- **Keep reading only the monthly statement** (ADR 0017). A month late, and its holdings count days whose trades only the next statement lists (`docs/known-issues.md`).

## Consequences

- `finchie.parser.v2`'s `Statement` gains `period_end`, and `statements` a column for it, empty when the period ends on the closing date. Migration 00032 sets it for the securities statements stored before, each a month's, to the month's last day.
- The parser gains `skis.daily`; `skis.securities` reports `period_end` and stays out of the Gmail filter.
- The owner imports the regenerated Gmail filter once, deleting the previous one, and uploads the daily reports since 2026-12-01. Earlier ones may come too: a monthly statement stands over them.
- With the daily reports read, a monthly statement shows the gap of `docs/known-issues.md` only when the reports of the days after its month are missing.
- Notes in ADRs 0013, 0014, 0017, and 0021 next to the sentences this changes.
