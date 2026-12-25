import {
    ledgerApi,
    need,
    type TransactionQuery,
    TRANSACTIONS_PAGE_SIZE as PAGE_SIZE,
} from "#lib/api/client.js";
import { closingRange } from "#lib/bills.js";
import { monthRange } from "#lib/dates.js";
import {
    pageCount,
    readFilters,
    searchPeriod,
    transactionsHref,
} from "#lib/filters.js";
import { wholeNumber } from "#lib/numbers.js";
import {
    defer,
    valueOf,
} from "#lib/stream.svelte.js";
import { redirect } from "@sveltejs/kit";
import type { PageLoad } from "./$types";

export const load = (async ({ fetch, url, parent, depends }) => {
    const client = ledgerApi({ fetch, depends });
    const { ledger } = await parent();
    const filters = readFilters(url.searchParams);
    const content = (async () => {
        const { latestMonth } = await valueOf(ledger);
        const period = searchPeriod(filters, latestMonth);
        const { kinds, institution, card, account, q, overseas, hideTransfers, sort, closing } = filters;

        const range = period === "all" ? undefined : monthRange(period);
        const query: TransactionQuery = {
            from: range?.from,
            to: range?.to,
            ...(closing ? closingRange(closing) : {}),
            kind: kinds.length > 0 ? kinds : undefined,
            institution: institution || undefined,
            card: card || undefined,
            account: account ? wholeNumber(account) : undefined,
            query: q || undefined,
            overseas: overseas || undefined,
            hideTransfers: hideTransfers || undefined,
            sort: sort === "newest" ? undefined : sort,
            limit: PAGE_SIZE,
            offset: (filters.page - 1) * PAGE_SIZE,
        };
        const result = need(await client.GET("/api/transactions", { params: { query } }));

        // A page past the end, from an old link or a page change made while a filter was loading.
        const pages = pageCount(result.total);
        if (filters.page > pages) {
            redirect(307, transactionsHref({ ...filters, page: pages }));
        }
        return { filters, result };
    })();
    return { content: await defer(content) };
}) satisfies PageLoad;
