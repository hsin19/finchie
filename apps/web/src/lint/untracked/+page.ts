import type { Load } from "@sveltejs/kit";
// What no-restricted-imports refuses in a route's module (rules.test.ts): the API without the ledger's
// tracking. Left out of `pnpm lint`.
import {
    api, // refused
    ledgerApi,
} from "#lib/api/client.js";

export const load = (async ({ fetch, depends }) => ({
    stale: await api(fetch).GET("/api/accounts"),
    fresh: await ledgerApi({ fetch, depends }).GET("/api/accounts"),
})) satisfies Load;
