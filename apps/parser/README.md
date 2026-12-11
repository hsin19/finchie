# parser

Stateless gRPC service, called by the backend only (ADR 0002), that turns a statement e-mail into the accounts it reports (ADR 0021), and opens one for the web app to show without its password (ADR 0012). The contract is [`proto/finchie/parser/v2/parser.proto`](../../proto/finchie/parser/v2/parser.proto); its comments define every field. `PARSERS` in `src/finchie_parser/parsers/__init__.py` lists the bank parsers; each one's module describes its statement and quotes its bank's password rule, which `passwords` applies (the national ID unless a parser overrides it).

## Development

```sh
task parser:test        # synthetic fixtures
task parser:test-real   # every statement in .local/statements must balance
task parser:lint
task parser:run         # gRPC on :50051
```

Settings are `PARSER_*` environment variables, the fields of `src/finchie_parser/settings.py`, and the standard `OTEL_*` ones (`telemetry.py`). `task parser:run` and `task parser:test-real` load `.local/parser.env`.

## Fixing a parser

- A statement that does not reconcile is reported, never made to: no number is adjusted to fit a check.
- Edge cases wait for a real statement. A format guessed from a review or from reading the code (wrapped lines,
  row types not seen yet, category fallbacks) is fixed only once a real statement fails to reconcile or to parse,
  with that statement as the example: fix the parser, add a synthetic fixture test, see `task parser:test-real`
  still pass (`task parser:sync-real` fetches every statement the deployment parsed into `.local/statements/`),
  see `task compare` change that statement's documents and no others, and parse the statement again (`r` on its
  page). Raise a case up front only when it would change data without failing reconciliation.

## Adding a parser

Beyond what the registry and the tests refuse:

- Add it to `PARSERS`.
- Test it with synthetic fixtures in `tests/test_<module>.py`, and add its claim and password rule to `tests/test_claims.py`.

## Image

Expose its port only on the internal network (`auth.py`). The `Dockerfile`'s Python and `.python-version` move together, by hand: Dependabot leaves Python alone.
