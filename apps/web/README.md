# web

The browser app (ADR 0007): a SvelteKit single-page app, embedded in the backend binary and served from the same origin as `/api`.

What each page shows is in its code: `src/routes/`, where a `+page.svelte` draws its `Content.svelte` once the data is in (`Loaded`). Shared code is in `src/lib/`, each module's header comment saying what it owns; every keyboard shortcut is in `src/lib/shortcuts.ts`. Installing to a home screen takes `static/manifest.json`, `icons.ts`, and `src/app.html`, which `src/lib/install.test.ts` keeps in step.

## Development

`task --list` shows the `web:` tasks. `task web:dev` proxies `/api` to the backend on :8080 (`task backend:run`); `task backend:web` builds the app into the backend, so the backend serves it.

## Pitfalls

- On the app's first page a load hands its data over still coming (`defer()`, `stream.svelte.ts`), so the content draws after SvelteKit has restored the scroll and run `afterNavigate`: a page that acts after its navigation does so on mount too (a statement's `?line=`). A load that needs the layout's data awaits `valueOf(ledger)`; awaiting `ledger` fails `await-thenable`.
- A load reads its URL before it returns, not in the data it defers: SvelteKit tracks only what a load reads until then, so a later read does not rerun the load when the URL changes.
- SvelteKit sets the scroll position at the very end of a navigation, after the page's `$effect`s ran; scroll to something in `afterNavigate`.
- `page.url` and `data` change only once a navigation's load is done. A control that changes the URL builds on the URL last asked for (`QueryRequests`), or a second change made while the first loads undoes it.
- A search box's text and the URL's `?q=` meet in `Search` (`search.svelte.ts`): use `SearchBox`, not a hand-made debounce.
- What a page keeps for Back goes through `snapshot()` from `$app/navigation` (as `documents/Content.svelte` does), not an exported `snapshot`: the content is not the route's component, and on the first page it mounts after SvelteKit restores. An exported one silently does nothing.
- A link with a query passes `svelte/no-navigation-without-resolve` only from a builder typed `ResolvedPathname`: use the one next to what reads that query (`urls.ts`'s header says where each is).
- Every load that reads the ledger calls `depends(LEDGER)` itself (`api/client.ts`); without it, its page goes stale after a change and nothing fails. A change to the ledger goes through `change()` (`api/mutations.ts`), which reports a failure and reloads it.
- The API never redirects: `api()` follows no redirect (`redirect: "manual"`) and takes one for Cloudflare Access asking to sign in (`session.ts`), so an endpoint that redirects would look like a session that ended. A request made outside `api()` (the upload's `XMLHttpRequest`) fails like a network error instead.
- `#lib` is a package.json subpath import, so an import names the file: `#lib/money.js` (for `money.ts`), `#lib/components/Tag.svelte`. Without it svelte-check cannot find the module.
- The service worker (`src/service-worker/`) has no router: it imports only modules that need none, such as `notices.ts` and `api/types.ts`. No check catches one that does.
- Icons are Lucide's. `layout.css` makes each as large as its text and sets it on the baseline, so one in a sentence or a link needs nothing more; a size of its own is a class (`size-3.5`), since that rule overrides the `size` prop. An icon that stands for an action has the action in words, as `aria-label` and `title`. Characters stay where they are text: `≈` and `·` in figures, the arrows of a menu path in a sentence, `⌘K` in a key's brackets.
