# Finchie

[![codecov](https://codecov.io/gh/hsin19/finchie/branch/main/graph/badge.svg)](https://codecov.io/gh/hsin19/finchie)

Finchie = Finance + Finch

A self-hosted personal finance platform. It turns bank and credit card statements into a ledger and tracks investments, so you can see where your money goes and where you stand.

## Components

**Apps** (`apps/`, one folder each, with its own toolchain and README)

| Path                            | What it is                                                                                                                                                                                                                                                                                                                                                                                     |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [`apps/backend`](apps/backend/) | Go. The only public service: API, document ingestion, background jobs, and the web app (embedded). Owns the database.                                                                                                                                                                                                                                                                          |
| [`apps/parser`](apps/parser/)   | Python. Stateless parser behind gRPC: a raw statement goes in, structured data comes out. Internal only.                                                                                                                                                                                                                                                                                       |
| [`apps/mailbox`](apps/mailbox/) | Cloudflare Email Worker. Takes statements Gmail forwards to an address on Email Routing and uploads them to the backend. Deployed by hand.                                                                                                                                                                                                                                                     |
| [`apps/cli`](apps/cli/)         | Python. The API as commands for AI agents and scripts, as the web app is for the owner: built at every run from the contract the backend serves, run with uvx, nothing installed. Reads the whole ledger through the agents' own service token.                                                                                                                                                |
| [`apps/web`](apps/web/)         | SvelteKit single-page app: an overview (what needs a look, bills, net worth, a year of income and spending), notifications pushed to a phone, statements, transactions, accounts with the investments' return, and upload; installs to a home screen. Built into the backend binary today; an app of its own, so it could also be served on its own (say, by a proxy in front of the backend). |

**Shared**

| Path                                 | What it is                                                                                                                                                                                                                                                                     |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [`proto/`](proto/)                   | gRPC contracts, managed with buf. Generated code is committed inside each app.                                                                                                                                                                                                 |
| [`e2e/`](e2e/)                       | Python. End-to-end tests: both images built from the tree, started with Postgres, and driven through the API with synthetic statements.                                                                                                                                        |
| [`.agents/skills/`](.agents/skills/) | Agent skills: [`finchie`](.agents/skills/finchie/SKILL.md) teaches an agent the CLI and the ledger's pitfalls. Agents in this repository find it (`.claude/skills` links here for Claude Code); elsewhere, install it with `npx skills add hsin19/finchie --skill finchie -g`. |

Design decisions and their reasons are in [`docs/adr/`](docs/adr/): 0001 rewrite as V2, 0002 architecture, 0003 tech stack, 0004 money and dates, 0005 ingestion pipeline, 0006 test data, 0007 web app, 0008 authentication, 0009 transaction parents, 0010 mail ingestion, 0011 telemetry, 0012 reading documents, 0013 accounts, 0014 recognizing statements, 0015 exchange rates, 0016 transfer links, 0017 securities accounts, 0018 exchange accounts, 0019 points, 0020 units and prices, 0021 statements as account reports, 0022 liability accounts, 0023 net worth over time, 0024 browser telemetry, 0025 backup and restore, 0026 finer reports of an account. An accepted one is not rewritten: a later correction goes in parentheses next to the sentence it affects, and one superseded entirely gets a new ADR and a pointer to it. Flaws known and left unfixed on purpose are in [`docs/known-issues.md`](docs/known-issues.md).

## Architecture

```
browser ── Cloudflare Access ── Tunnel ──▶ backend (Go) ── gRPC ──▶ parser (Python)
                                             │
                                             └── Postgres
```

- The backend serves the web app and the API from one origin; the app is a static build embedded in the binary.
- The backend stores every uploaded document as-is, then a background job asks the parser to read it. Parsed results can always be rebuilt from the stored originals.
- Every parsed statement is reconciled: the transactions must add up to the amount printed on the statement. Statements that don't are kept but flagged for review instead of being trusted.
- The parser never touches the database. Retries, back-off, and concurrency limits live in the backend's job queue.

## Supported statements

| Institution          | Statements                                   | Notes                                                                                                                                                                           |
| -------------------- | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| E.SUN Bank           | Card bill, combined statement (`綜合對帳單`) |                                                                                                                                                                                 |
| Taishin Bank         | Card bill, combined statement (`綜合對帳單`) | One bill can list several Richart cards                                                                                                                                         |
| Cathay United Bank   | Card bill, e-passbook (`電子存摺`)           | Deposit accounts come from the e-passbook exported from the CUBE app, since the monthly bank statement e-mail carries only a link                                               |
| HSBC Taiwan          | Card bill                                    | Transaction descriptions are images, read with OCR                                                                                                                              |
| CTBC Bank            | Bank statement (`對帳單`)                    | Its Chinese text has no Unicode mapping, so it is read with OCR                                                                                                                 |
| Taipei Fubon Bank    | Bank statement (`銀行對帳單`)                |                                                                                                                                                                                 |
| Next Bank            | Combined statement (`綜合對帳單`)            |                                                                                                                                                                                 |
| Shin Kong Securities | Daily trade report (`證券帳務回報通知`)      | Each prints the day's trades and the whole holdings. The monthly statement (`證券月對帳單`) is no longer forwarded, and one uploaded stands over its month's reports (ADR 0026) |

A password-protected PDF opens with the password its bank's own rule builds from the owner's details ([ADR 0014](docs/adr/0014-recognizing-statements.md)); each parser's `passwords` states its bank's rule, and `PARSERS` in `apps/parser` lists the parsers. Crypto exchanges send no statements: MAX, Binance, and Bitget are read through read-only API keys ([ADR 0018](docs/adr/0018-exchange-accounts.md)).

Statements are taken as e-mails only ([ADR 0014](docs/adr/0014-recognizing-statements.md)). Let Gmail forward them to the mailbox, which uploads them as they arrive ([ADR 0010](docs/adr/0010-mail-ingestion.md)): the documents page offers the Gmail filter to import, generated from the parsers. Or upload the `.eml` by hand, as the bank sent it or forwarded. A statement opens in the browser as its PDF, decrypted, without the password ([ADR 0012](docs/adr/0012-reading-documents.md)).

## Getting started

Prerequisites: Go 1.27+, [uv](https://docs.astral.sh/uv/), Node 26 and pnpm, [Task](https://taskfile.dev/), Docker (for Postgres).

```sh
task --list              # everything you can run
task web:install         # web dependencies
task fix                 # fix lint and format, as far as the tools can by themselves
task check:slim          # after every change: proto checks, lint, tests, and the web build, at the same time
task check               # before a pull request: that and e2e (needs docker buildx), so everything CI runs
docker compose up -d     # local Postgres
task parser:run          # gRPC on :50051
task backend:web         # build the web app into the backend (optional for API-only work)
task backend:run         # HTTP on :8080: the web app and /api
task web:dev             # or: Vite on :5173 with hot reload, /api proxied to :8080
curl -F file=@statement.eml localhost:8080/api/documents
```

Local configuration and secrets go in `.local/` (gitignored):

| File                                   | Contents                                                                                                                       |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `.local/backend.env`                   | `BACKEND_DATABASE_URL=postgres://finchie:finchie@localhost:5432/finchie?sslmode=disable`                                       |
| `.local/parser.env`                    | `PARSER_IDENTITY__NATIONAL_ID=…` and `PARSER_IDENTITY__BIRTH_DATE=…`: the details the banks' PDF password rules use (ADR 0014) |
| `.local/statements/`                   | Real statement e-mails (`.eml`) for `task parser:test-real`; `task parser:sync-real` fetches every one the deployment parsed   |
| `.local/documents/`, `.local/compare/` | `task compare`'s copy of every document the deployment holds, and what each comparison read back and the diff                  |

`docker compose --profile app up --build` runs Postgres, the parser, and the backend (web app included) as containers (needs BuildKit, i.e. `docker buildx`). See each service's README for every variable it reads.

## CI and releases

GitHub Actions in [`.github/workflows/`](.github/workflows/README.md): `check.yml` runs on PRs, pushes to `main`, and releases. Every night at 00:23 Taipei, `main` is released when what the images are built from changed since the last release (minor with a `feat`, else patch). Pushing a `v*` tag (`git tag v2.0.0 && git push origin v2.0.0`) builds both images for `linux/amd64` and `linux/arm64`, smoke-checks each, and publishes `ghcr.io/hsin19/finchie-backend` and `ghcr.io/hsin19/finchie-parser` tagged `2.0.0`, `2.0` (moved only when this is the highest `2.0.x` release), and `sha-<short sha>`.

## Deployment

The homelab's Docker Compose runs the released images behind Cloudflare Tunnel and Access. Only the backend is reachable from outside; the parser stays on the internal network. Pin a version tag, never `latest`.

Sign-in is Cloudflare Access with Google, and the backend also verifies every request's Access token (ADR 0008): set `BACKEND_ACCESS_TEAM_DOMAIN` and `BACKEND_ACCESS_AUD` there. Set `BACKEND_ACCESS_AGENT_CLIENT_ID` for the agents' service token, which may also read (the CLI, `apps/cli`), `BACKEND_MAILBOX_ADDRESS` for the Gmail filter download, `BACKEND_MAX_*`, `BACKEND_BINANCE_*`, and `BACKEND_BITGET_*` for the exchanges' read-only API keys (ADR 0018), and `PARSER_IDENTITY__*` for the parser's PDF passwords.
