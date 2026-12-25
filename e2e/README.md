# End-to-end tests

The parser and backend images, started together with Postgres as local development starts them (the repository's [`compose.yaml`](../compose.yaml), with this folder's [`compose.yaml`](compose.yaml) changing only what a test run needs), driven through the backend's API as the mailbox and the web app use it. What each app's own tests replace with a fake runs for real here: the upload, River's queue and workers, the gRPC call to the parser with its token, the PDF opened with the owner's details, OCR, the database, and the API reading it back.

Statements are synthetic and built for each run ([`tests/statements.py`](tests/statements.py), ADR 0006); the parser opens them with the synthetic national ID this folder's `compose.yaml` gives it, never `.local/parser.env`. The backend reaches nothing past the stack (a proxy that refuses), so exchange rates and quotes stay out.

```sh
task e2e:test             # build both images from this tree, start them, run the tests, remove the stack
E2E_KEEP=1 task e2e:test  # leave it running: docker compose -f compose.yaml -f e2e/compose.yaml port backend 8080
E2E_PARSER_IMAGE=ghcr.io/hsin19/finchie-parser:2.22.2 E2E_BACKEND_IMAGE=ghcr.io/hsin19/finchie-backend:2.22.2 \
  task e2e:test           # test images built elsewhere, both or neither
```

Building needs BuildKit (`docker buildx`): the Dockerfiles cache with `RUN --mount`. With Colima, `failed to lookup address information` while building means that the computer has changed networks since Colima started, and it still asks the old network's DNS server: `colima restart`. CI runs the tests in `check.yml`'s "End to end" job, so on every PR, push to `main`, and release. A failing test's report ends with the stack's logs.

A test uploads through `Api` ([`tests/stack.py`](tests/stack.py)) and asserts on what the API returns, never on the database. A statement of another bank or another flow is built in `tests/statements.py`, from rows its parser reads.
