import type { Load } from "@sveltejs/kit";
// What finchie/load-reads-url-first refuses and lets through (rules.test.ts): each line marked as refused is
// reported, and no other. Left out of `pnpm lint`.
import { defer } from "#lib/stream.svelte.js";

export const load = (async ({ url, params, route, parent }) => {
    const { searchParams } = url;
    const query = searchParams.get("q");
    const { id } = params;
    const content = (async () => ({
        query,
        id,
        above: await parent(),
        page: url.searchParams.get("page"), // refused
        sort: searchParams.get("sort"), // refused
        same: params.id, // refused
        route: route.id, // refused
        link: new URL("https://finchie.test").href,
    }))();
    return { content: await defer(content), all: url.searchParams.has("all") };
}) satisfies Load;
