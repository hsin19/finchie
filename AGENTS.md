# AGENTS.md

Rules and conventions for coding agents working in this repository. The project overview is in [`README.md`](README.md); design decisions are in [`docs/adr/`](docs/adr/).

## Project at a glance

Self-hosted personal finance platform: a Go backend that owns the database and the API, a stateless Python parser behind gRPC (ADR 0002), and a SvelteKit web app embedded in the backend (ADR 0007).

| Path | Contents |
|---|---|
| `apps/backend/` | Go. API, document ingestion, River jobs, Postgres schema |
| `apps/parser/` | Python. gRPC server that turns statements into structured data |
| `apps/web/` | SvelteKit single-page app; its build is embedded in the backend |
| `apps/cli/` | Python. The API as commands for AI agents, built at run time from the contract the backend serves: a change to `openapi.yaml` needs no change here |
| `apps/mailbox/` | Cloudflare Email Worker: uploads statements Gmail forwards; deployed by hand (`task mailbox:deploy`) |
| `proto/` | gRPC contracts (buf). Edit here, then regenerate |
| `.agents/skills/finchie/` | The agent skill for the CLI (`.claude/skills` links to `.agents/skills`, for Claude Code). Keep it to what `--help` cannot say; `task cli:test` fails on a command or option it names that the contract lacks |
| `docs/adr/` | Design decisions |

V1, before the rewrite (ADR 0001), lives only at tag `v1.0.0`; look there for its code (for example the IMAP fetcher), not on `main`.

## Product principle: no work for the owner

Finchie exists to take work off its owner, never to hand them any. V1 died of a chore (re-authorizing Gmail every seven days, ADR 0001). Check every proposal against this first.

- Data comes only from sources that keep arriving by themselves: statement e-mails Gmail forwards, read-only API keys that do not expire. Anything that needs periodic re-authorization is out.
- Configuration happens at most once. Accounts, cards, and the like are discovered from what their sources report (ADR 0013), not set up by hand.
- Quiet unless action is needed: an unbalanced statement, money that moved unseen between two balances of an account, a card bill not paid automatically. Nothing else notifies.
- Manual input is an optional supplement, never what a feature depends on. A feature that needs someone to keep rules up to date, such as card promotions, stays out unless its data can come by itself.

## Build and test

Run from the repository root; `task --list` shows everything.

```sh
task proto              # regenerate Go and Python code from proto/ (commit the output)
task parser:generate    # regenerate the Gmail filter from the parsers' claims (commit it)
task backend:generate   # regenerate sqlc and oapi-codegen output (commit it)
task parser:test
task parser:lint
task backend:test       # integration tests start Postgres with testcontainers; skipped without Docker, except in CI
task backend:lint
task web:generate       # regenerate the web app's API types after editing openapi.yaml (commit them)
task cli:test           # the CLI against a fake API and every operation of openapi.yaml
task cli:lint
task web:check          # dprint, ESLint, svelte-check, Vitest, build
task web:dev            # Vite on :5173, /api proxied to the backend on :8080
task backend:web        # build apps/web/ into the backend, so `task backend:run` serves the UI
task check              # everything CI runs (except the generated-code check, which needs a clean tree)
docker compose up -d    # local Postgres for `task backend:run`
.github/scripts/smoke.sh backend <image>   # the release smoke check, against a local image
```

- Each app's `test` task also writes a coverage report and `junit.xml` (both git-ignored), which CI uploads to Codecov per app (`codecov.yml`).
- CI lives in `.github/workflows/` (layout in its README). `check.yml` is the only definition of the checks and calls Task targets; a new check goes into a Taskfile and into `check.yml`, nowhere else. Releases are `v*` tags.

- Generated code is committed; never edit it by hand:

  | Generated | From | Command |
  |---|---|---|
  | `apps/backend/internal/gen/`, `apps/parser/src/finchie/` | `proto/` | `task proto` |
  | `apps/backend/internal/db/dbq/` | `internal/db/queries/*.sql`, migrations | `task backend:generate` |
  | `apps/backend/internal/api/openapi.gen.go` | `apps/backend/api/openapi.yaml` | `task backend:generate` |
  | `apps/web/src/lib/api/schema.d.ts` | `apps/backend/api/openapi.yaml` | `task web:generate` |
  | `apps/backend/internal/mailfilter/gmail-filters.xml` | the parsers' claims (sender domains, subject terms) | `task parser:generate` |

- `buf breaking` guards the proto contract against incompatible changes once it exists on `main`: CI compares a push to `main` with the commit before it and a PR with `main`; locally `task proto:breaking AGAINST=<ref>` (default `main`).
- Real-statement regression: put statement e-mails (`.eml`, never bare PDFs: ADR 0014) in `.local/statements/`, the details the banks' password rules use (`PARSER_IDENTITY__*`) in `.local/parser.env`, and run `task parser:test-real`. It asserts that every statement reconciles. `task parser:sync-real` fills the folder through the CLI (its settings, `apps/cli/README.md`) with every statement the deployment parsed, fetching only what is not there yet. These files never leave `.local/` (ADR 0006).
- Integration tests and local Compose need a Docker daemon. On Colima, testcontainers needs `DOCKER_HOST` or `docker context use colima`; the backend Taskfile sets the socket override it also needs.
- Changed behavior needs a test. When fixing a bug, first make sure the new test fails without the fix.

## Conventions

- **English everywhere**: code, comments, docs, commit messages, log and error strings.
- Comments only for what the code cannot say: why, constraints, pitfalls. Don't restate the code.
- Money and dates follow ADR 0004: no floats for amounts, every amount has a currency, statement dates are dates without time zones.
- The parser stays stateless: no database, no files written outside temp space, no network calls. Anything stateful belongs in the backend. The network calls are checked by `apps/parser/tests/conftest.py`, in `task parser:test` and `task parser:test-real`: it refuses every connection and name lookup past the machine, and a test whose code catches the refusal fails all the same (`tests/test_offline.py`).
- gRPC status codes carry the retry decision (ADR 0005). A parser that cannot handle a document returns `UNIMPLEMENTED`; a wrong password is `FAILED_PRECONDITION`.
- Each bank parser reconciles its own statements. Never "fix" a mismatch by adjusting numbers; report it.
- Parser edge cases are fixed when a real statement shows them, not in advance. Format guesses from a review or from reading the code (wrapped lines, row types not seen yet, category fallbacks) wait until a real statement fails to reconcile or to parse; then fix it with that statement as the example: fix the parser, add a synthetic fixture test, run `task parser:test-real` to see the other statements still pass, and re-parse the statement (`r` on its page). Raise a case up front only when it would change data without failing reconciliation.
- Python: type hints everywhere, checked by mypy (strict); ruff for lint and format, pytest. Test names describe behavior (`test_taishin_splits_wrapped_merchant_lines`).
- Go: `gofmt`, golangci-lint, errors wrapped with `%w`, `context.Context` first. SQL lives in `.sql` files for sqlc, not in Go strings.
- Schema changes are new goose migrations; never edit an applied one.
- A SQL literal whose type its context leaves open gets a `::` cast: a key of `jsonb_build_object` is `'id'::text`, a day after a date is `+ '1 day'::interval`, not `+ 1`. The deployment's Database Observability (Grafana Alloy) prepares every query with its constants turned into untyped parameters, and one Postgres cannot type leaves the query unplannable, with an error in its log each time the query runs. Use the `::` form: `interval '1 day'` becomes `interval $1`, which does not parse. A literal its context fixes (`= 1`, `ON true`, `round(x, 2)`) needs no cast. Checked by `TestEveryQueryPlansWithItsConstantsTurnedIntoParameters` (`apps/backend/internal/db/queries_test.go`, in `task backend:test`): it plans every read query as Alloy does, from the text `pg_stat_statements` keeps of it, and names the file, the query, and the literal.
- Web (SvelteKit 3, Svelte 5 runes): see [`apps/web/README.md`](apps/web/README.md) for its pitfalls. Format with dprint (`task web:fmt`), not Prettier. Amounts go through `#lib/money.js`, never `Number` arithmetic. Every filter belongs in the URL.

## Documentation rules

- **After changing a file, check whether the `README.md` in each parent directory, up to the repository root, needs updating.**
- A flaw left unfixed on purpose goes into [`docs/known-issues.md`](docs/known-issues.md): what the owner sees, why, and why it is left. Look there before fixing what seems a bug; a fix removes its entry.
- Design decisions go into an ADR: `docs/adr/NNNN-<slug>.md`, same format as the existing ones. Don't rewrite an accepted ADR; add later corrections or exceptions in parentheses next to the sentence they affect. Superseding one entirely means a new ADR, a pointer to it from the old one, and an updated ADR list in the root `README.md`.

## Commits

- Agents commit without being asked, one finished unit of work per commit, once its checks pass. Commit with `git ccc`, which writes the message (`git ccc "# <focus>"` steers it). With nothing staged it stages everything, so when the tree holds other changes, stage the unit's files first. Push only when asked.
- Conventional Commits in English: `type(scope): summary`. Scopes: `backend`, `parser`, `mailbox`, `cli`, `proto`, `web`, `docs`; omit for changes across components.

## Secrets and local state

None of these are under version control. Don't add them, and don't print their contents.

| Path / variable | Contents |
|---|---|
| `.local/` | Real statements, local env files, anything personal |
| `PARSER_IDENTITY__*` | The owner's details the banks' password rules use, such as the national ID (ADR 0014). Check whether one is set by name only |
| `PARSER_PDF_PASSWORDS__<INSTITUTION>` | PDF passwords for the parser. Check whether one is set by name only |
| `PARSER_TOKEN`, `BACKEND_PARSER_TOKEN` | The secret the backend sends the parser |
| `BACKEND_DATABASE_URL` | Postgres connection string |
| `BACKEND_MAX_*`, `BACKEND_BINANCE_*`, `BACKEND_BITGET_*` | Exchanges' read-only API keys (ADR 0018). Check whether one is set by name only |
| `~/.config/finchie/config.toml`, `FINCHIE_CLIENT_SECRET` | The CLI's service token, which reads the whole ledger |
