# Known issues

Flaws known and left unfixed on purpose: what the owner sees, why it happens, and why it is left. A fix removes its entry; what the fix changes goes where it belongs, an ADR or a note in one.

## A gap that closes when the next statement arrives

- **Seen**: A statement arrives, and an account is flagged, and notified, as a gap. When the account's next statement arrives, the gap closes by itself.
- **Why**: Continuity checks a balance against the lines dated up to it (ADR 0013). A statement whose balance is dated after the last day it lists lines for counts movements that only a later statement lists, and until that one arrives no line explains them. Any account kind continuity checks (deposit, securities, points) would show it. Today only Shin Kong Securities' monthly statement has that shape: it lists the month's trades but prints the holdings a few days into the next month, counting those days' trades (ADR 0017). So it shows only when one of those days has a trade: 2026-06's statement holds 皇將 on 07-02, counting a buy dated 07-02 that 2026-07's statement lists.
- **Left because**: It needs a trade in the first days of a month, and it closes by itself.
