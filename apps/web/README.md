# web

The browser app (ADR 0007): a SvelteKit single-page app, embedded in the backend binary and served from the same origin as `/api`.

What each page shows is in its code: `src/routes/`, where a `+page.svelte` draws its `Content.svelte` once the data is in (`Loaded`). Shared code is in `src/lib/`, each module's header comment saying what it owns; every keyboard shortcut is in `src/lib/shortcuts.ts`. Installing to a home screen takes `static/manifest.json`, `icons.ts`, and `src/app.html`, which `src/lib/install.test.ts` keeps in step.

## Development

`task --list` shows the `web:` tasks. `task web:dev` proxies `/api` to the backend on :8080 (`task backend:run`); `task backend:web` builds the app into the backend, so the backend serves it.

Vite, Vitest, and Oxfmt, which formats, come with [Vite+](https://viteplus.dev) (`vp`), configured in `vite.config.ts`; ESLint and svelte-check stay beside it, since its linter, Oxlint, cannot read a component's template. The formatting in `vite.shared.ts` and the lint rules in `eslint.shared.js` are shared by the owner's repositories: the originals are in hsin19/actions, and `lint-repo --fix` brings them here. The app's own rules are in `eslint.config.js`.

## Pitfalls

- On the app's first page a load hands its data over still coming (`defer()`, `stream.svelte.ts`), so the content draws after SvelteKit has restored the scroll and run `afterNavigate`: a page that acts after its navigation does so on mount too (a statement's `?line=`). A load that needs the layout's data awaits `valueOf(ledger)`; awaiting `ledger` fails `await-thenable`.
- SvelteKit sets the scroll position at the very end of a navigation, after the page's `$effect`s ran; scroll to something in `afterNavigate`.
- `page.url` and `data` change only once a navigation's load is done. A control that changes the URL builds on the URL last asked for (`QueryRequests`), or a second change made while the first loads undoes it.
- A search box's text and the URL's `?q=` meet in `Search` (`search.svelte.ts`): use `SearchBox`, not a hand-made debounce.
- A link with a query passes `svelte/no-navigation-without-resolve` only from a builder typed `ResolvedPathname`: use the one next to what reads that query (`urls.ts`'s header says where each is).
- Where two values that can both be Chinese stand side by side (a bank's name and an account's), the space between them goes inside one expression (`named()`, or a template literal). Between two `{…}`, Oxfmt may turn it into a line break, which Firefox does not show between Chinese characters.
- Icons are Lucide's. `layout.css` makes each as large as its text and sets it on the baseline, so one in a sentence or a link needs nothing more; a size of its own is a class (`size-3.5`), since that rule overrides the `size` prop. An icon that stands for an action has the action in words, as `aria-label` and `title`. Characters stay where they are text: `≈` and `·` in figures, the arrows of a menu path in a sentence, `⌘K` in a key's brackets.
