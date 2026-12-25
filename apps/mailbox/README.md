# mailbox

A Cloudflare Email Worker that takes statements Gmail forwards to an address on Email Routing and
uploads each e-mail to the backend, exactly as a person uploading the `.eml` would. Design and
reasons: [ADR 0010](../../docs/adr/0010-mail-ingestion.md).

## Setting it up

Its settings are Worker secrets, listed in [`wrangler.jsonc`](wrangler.jsonc). `OWNER_EMAIL` has to
be a verified destination address in Email Routing before the finchie address is added as a
forwarding address in Gmail: `message.forward()` only reaches verified destinations, so until then
Gmail's confirmation bounces instead of reaching the owner.

Import the Gmail filter the web app's documents page offers (Gmail: Settings, Filters and Blocked
Addresses, Import filters), with "apply to matching conversations" if the old statements should get
its label too. Import it again after a new kind of statement is supported, deleting the previous
one. A filter of the owner's own that already forwards statements has to stop forwarding, or each
arrives twice.

## Commands

```bash
task mailbox:install
task mailbox:fix
task mailbox:lint mailbox:test
task mailbox:deploy    # by hand; `pnpm exec wrangler login` once first
```

Formatting, lint, types, and tests are [Vite+](https://viteplus.dev)'s (`vp`), configured in
`vite.config.ts`; wrangler bundles the Worker. The formatting and the lint rules in `vite.shared.ts`
are shared by the owner's TypeScript repositories: the original is in hsin19/actions, and
`lint-repo --fix` brings it here.
