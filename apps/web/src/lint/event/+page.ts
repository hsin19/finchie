// What finchie/load-reads-url-first refuses of a load that takes its event whole (rules.test.ts). Left out of
// `pnpm lint`.
import type { Load } from "@sveltejs/kit";

export const load = (async (event) => {
    const later = () => Promise.resolve(event.url.href); // refused
    return {
        now: event.url.href,
        later: await later(),
        depends: () => event.depends("app:ledger"),
    };
}) satisfies Load;
