import {
    api,
    LEDGER,
    need,
    type Settings,
} from "#lib/api/client.js";
import {
    type Month,
    monthOf,
    monthsBetween,
    shiftMonth,
    thisMonth,
} from "#lib/dates.js";
import { defer } from "#lib/stream.svelte.js";
import { startTelemetry } from "#lib/telemetry.js";
import {
    dev,
    version,
} from "$app/env";
import type { LayoutLoad } from "./$types";

// A single-page app: nothing renders on a server, the backend serves the shell for every route
// (ADR 0007).
export const ssr = false;

/** As many as the API gives in one response: the layout's statements and documents are the newest this many, a
 * window, never a complete list to join against. A page showing one statement or document loads it itself. */
const WINDOW = 500;

// The deployment's settings do not change while the app is open: loaded once, not with the ledger.
let settings: Promise<Settings> | undefined;

export const load = (async ({ fetch, depends }) => {
    depends(LEDGER);
    const client = api(fetch);
    if (!settings) {
        settings = client.GET("/api/settings").then(need);
        // Telemetry starts once the deployment says where it goes; failing, it leaves the app as it is.
        void settings.then(({ faroUrl }) => startTelemetry(faroUrl, { version, dev })).catch(() => undefined);
    }
    // Every page shows this beside its own data; on the app's first page it comes while the layout draws.
    return { ledger: await defer(ledger(client, settings)) };
}) satisfies LayoutLoad;

async function ledger(client: ReturnType<typeof api>, deployment: Promise<Settings>) {
    const [statements, documents, pending, newest, notifications, settled] = await Promise.all([
        client.GET("/api/statements", { params: { query: { limit: WINDOW } } }),
        client.GET("/api/documents", { params: { query: { limit: WINDOW } } }),
        client.GET("/api/documents", { params: { query: { state: ["pending"], limit: WINDOW } } }),
        client.GET("/api/transactions", { params: { query: { limit: 1 } } }),
        client.GET("/api/notifications", { params: { query: { open: true, limit: WINDOW } } }),
        deployment.catch((error: unknown) => {
            settings = undefined;
            throw error;
        }),
    ]);

    const newestDate = need(newest).items[0]?.transactionDate;
    // Pages default to the month of the newest transaction: the latest month with data.
    const latestMonth: Month = newestDate ? monthOf(newestDate) : thisMonth();
    const statementList = need(statements);
    // A statement covers about a month before its closing date, sometimes two.
    const oldestClosing = statementList.at(-1)?.closingDate;
    const oldest = oldestClosing ? shiftMonth(monthOf(oldestClosing), -2) : latestMonth;
    const newestMonth = latestMonth > thisMonth() ? latestMonth : thisMonth();

    const docPage = need(documents);
    const notified = need(notifications);
    return {
        settings: settled,
        // The newest card statements, newest first: a window, not all of them, though years of them
        // fit. What adds them up (a month's bill, the year so far, what is unpaid) is recent; the
        // statement list (/statements?all) and the month picker say how many are shown.
        statements: statementList,
        // The newest documents: a window, for what pages show beside the ledger. /documents pages
        // through them all; a page that shows one document loads it itself.
        documents: docPage.items,
        // Every pending document, however old: what the poll follows (+layout.svelte).
        pending: need(pending).items,
        // Counts over every document, not the window.
        documentsByState: docPage.byState,
        // What needs the owner and is not resolved (internal/notify): the overview's attention list, and
        // how many the owner has not seen, beside the link to /notifications.
        notifications: notified.items,
        unread: notified.unread,
        latestMonth,
        months: monthsBetween(oldest, newestMonth),
    };
}
