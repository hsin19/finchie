# backend

The only public service (ADR 0002). It stores uploaded documents, parses them in background jobs through the parser service, keeps the results in Postgres, and serves them over HTTP together with the web app (ADR 0007).

- The API: [`api/openapi.yaml`](api/openapi.yaml), also served as JSON at `/api/openapi.json`.
- Settings: `BACKEND_*` in [`internal/config/config.go`](internal/config/config.go), `OTEL_*` in [`internal/telemetry`](internal/telemetry/telemetry.go).
- Code: each package says what it holds in its doc comment, except `internal/domain`, which holds the rules; `internal/api` has none of its own and shows what the domain works out.
- Commands: `task --list`, the `backend:` ones.

## Deployment

The backend needs outbound access to:

- Rates to NT$ (`internal/rates`): `cdn.jsdelivr.net`, else `latest.currency-api.pages.dev`. Without either, only NT$ balances and what the exchanges and the owner price have a worth.
- Securities' closes (`internal/quotes`): `openapi.twse.com.tw`, `www.tpex.org.tw`.
- The exchanges whose keys are set (`internal/exchanges`): `max-api.maicoin.com`, `api.binance.com`, `api.bitget.com`. Create Binance's key without an IP restriction.
- The browsers' push services (`internal/push`): `fcm.googleapis.com` (Chrome, Android), `web.push.apple.com` (Safari, iOS), `updates.push.services.mozilla.com` (Firefox).

A parse running at shutdown gets 30 seconds to finish, then is retried after the restart: give the container longer than that to stop (Compose `stop_grace_period`; Docker's default is 10 seconds).

Restore a backup (`/backend restore`, ADR 0025) before the backend first starts on the database: restore refuses one the backend has already migrated.
