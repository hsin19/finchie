# AGENTS.md

What a coding agent in this repository needs and no check enforces. Run `task check:slim` after every change. `task check`, for before a pull request, adds the end-to-end tests, so it runs everything CI runs. Their failures say what to do. `task fix` fixes lint and format, as far as the tools can by themselves; `task --list` shows every task.

## Product principle: no work for the owner

Finchie exists to take work off its owner, never to hand them any. V1 died of a chore (re-authorizing Gmail every seven days, ADR 0001). Check every proposal against this first.

- Data comes only from sources that keep arriving by themselves: statement e-mails Gmail forwards, read-only API keys that do not expire. Anything that needs periodic re-authorization is out.
- Configuration happens at most once. Accounts, cards, and the like are discovered from what their sources report (ADR 0013), not set up by hand.
- Quiet unless action is needed: an unbalanced statement, money that moved unseen between two balances of an account, a card bill not paid automatically. Nothing else notifies.
- Manual input is an optional supplement, never what a feature depends on. A feature that needs someone to keep rules up to date, such as card promotions, stays out unless its data can come by itself.

## Working here

- Changed behavior needs a test. When fixing a bug, first make sure the new test fails without the fix.
- English everywhere: code, comments, docs, commit messages, log and error strings.
- Comments only for what the code cannot say: why, constraints, pitfalls. Test names describe behavior (`test_taishin_splits_wrapped_merchant_lines`).
- Web: every filter belongs in the URL; [`apps/web/README.md`](apps/web/README.md) has the app's pitfalls.
- After changing a file, check whether the `README.md` in each parent directory, up to the repository root, needs updating.
- A flaw left unfixed on purpose goes into [`docs/known-issues.md`](docs/known-issues.md): what the owner sees, why, and why it is left. Look there before fixing what seems a bug; a fix removes its entry.
- A commit scope is a component (`backend`, `parser`, `web`, `cli`, `mailbox`, `proto`, `docs`), left out for a change across them; `task history` fails on any other.

## Secrets and local state

None of these are under version control. Don't add them, and don't print their contents.

| Path / variable                                          | Contents                                                                                                                     |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `.local/`                                                | Real statements, local env files, anything personal                                                                          |
| `PARSER_IDENTITY__*`                                     | The owner's details the banks' password rules use, such as the national ID (ADR 0014). Check whether one is set by name only |
| `PARSER_PDF_PASSWORDS__<INSTITUTION>`                    | PDF passwords for the parser. Check whether one is set by name only                                                          |
| `PARSER_TOKEN`, `BACKEND_PARSER_TOKEN`                   | The secret the backend sends the parser                                                                                      |
| `BACKEND_DATABASE_URL`                                   | Postgres connection string                                                                                                   |
| `BACKEND_MAX_*`, `BACKEND_BINANCE_*`, `BACKEND_BITGET_*` | Exchanges' read-only API keys (ADR 0018). Check whether one is set by name only                                              |
| `~/.config/finchie/config.toml`, `FINCHIE_CLIENT_SECRET` | The CLI's service token, which reads the whole ledger                                                                        |
