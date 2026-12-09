# proto

gRPC contracts, managed with [buf](https://buf.build/) (`buf.yaml` and `buf.gen.yaml` at the repository root): `finchie.parser.v2`, which `apps/parser` serves and `apps/backend` calls.

```sh
task proto          # format, lint, regenerate Go and Python code
task proto:check    # format, lint, and breaking-change check against main
```

## Conventions

- Amounts are `google.type.Decimal`, dates on statements are `google.type.Date` (ADR 0004).
- `buf breaking` refuses an incompatible edit to `v2`: a breaking change is a new package version (`v3`).
