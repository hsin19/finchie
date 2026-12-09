# Known issues

Flaws known and left unfixed on purpose: what the owner sees, why it happens, and why it is left. A fix removes its entry; what the fix changes goes where it belongs, an ADR or a note in one.

## A gap that closes when the next statement arrives

- **Seen**: A statement arrives, and an account is flagged, and notified, as a gap. When the account's next statement arrives, the gap closes by itself.
- **Why**: Continuity checks a balance against the lines dated up to it (ADR 0013). A statement whose balance is dated after the last day it lists lines for counts movements that only a later statement lists, and until that one arrives no line explains them. Any account kind continuity checks (deposit, securities, points) would show it. Today only Shin Kong Securities' monthly statement has that shape: it lists the month's trades but prints the holdings a few days into the next month, counting those days' trades (ADR 0017). So it shows only when one of those days has a trade: a month's statement whose holdings are dated the 2nd of the next month counts a buy made that day, which only the next month's statement lists. The daily trade reports list those trades the evening they happen (ADR 0026), so it shows only for a monthly statement uploaded without the reports of the days after its month.
- **Left because**: The monthly statement is no longer forwarded, and it needs a trade in the first days of a month; it closes by itself.

## Deleting a failed statement leaves the days it stood over empty

- **Seen**: A document whose statement stood over other statements' days fails to parse and is deleted, such as a monthly securities statement over its month's daily reports, or a Cathay e-passbook export over an earlier one. Those days then have no lines, and the account shows a gap.
- **Why**: Over the days two statements share, the other's lines and balances are deleted, not hidden (ADR 0013, ADR 0026). A failed parse deletes the document's statement. Parsed again once the parser is fixed, the statement stands over those days again, so nothing is lost unless the document is deleted instead.
- **Left because**: A parse that fails is fixed in the parser, which brings the statement back. Parsing the other documents again (`r` on each one's page) brings their days back.
