import {
    // eslint-disable-next-line no-restricted-imports -- reloaded with the ledger, the list would lose the pages scrolled in since; each document's state comes from the layout, which has the newest and every pending one
    api,
    need,
} from "#lib/api/client.js";
import { documentQuery, readDocumentFilters } from "#lib/documents.js";
import { defer } from "#lib/stream.svelte.js";
import type { PageLoad } from "./$types";

// The first page; the page itself loads the rest as the list scrolls.
export const load = (async ({ fetch, url }) => {
    const filters = readDocumentFilters(url.searchParams);
    const content = api(fetch)
        .GET("/api/documents", { params: { query: documentQuery(filters) } })
        .then((first) => ({ filters, first: need(first) }));
    return { content: await defer(content) };
}) satisfies PageLoad;
