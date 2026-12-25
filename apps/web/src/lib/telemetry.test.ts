// @vitest-environment happy-dom
import type { TransportItem } from "@grafana/faro-web-sdk";
import { error, redirect } from "@sveltejs/kit";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { scrub, withoutQuery } from "./telemetry";

const pushError = vi.fn();
vi.mock("@grafana/faro-web-sdk", () => ({
    getWebInstrumentations: () => [],
    initializeFaro: () => ({ api: { pushError, setPage: vi.fn() } }),
}));
vi.mock("@grafana/faro-web-tracing", () => ({ TracingInstrumentation: vi.fn() }));

describe("withoutQuery", () => {
    it("drops the query and fragment of every URL in the text", () => {
        expect(withoutQuery("https://finchie.test/transactions?q=rent&m=2026-10#top")).toBe(
            "https://finchie.test/transactions",
        );
        expect(withoutQuery("https://finchie.test?q=rent")).toBe("https://finchie.test");
        expect(withoutQuery("/api/transactions?query=rent&limit=1")).toBe("/api/transactions");
        expect(withoutQuery("/statements/5#line-3")).toBe("/statements/5");
        expect(
            withoutQuery("GET /api/documents?query=bill failed: 500, then /api/settings?x ok"),
        ).toBe("GET /api/documents failed: 500, then /api/settings ok");
    });

    it("leaves what holds no query as it is", () => {
        for (const text of [
            "https://finchie.test/_app/immutable/chunks/a.js:1:234",
            "/statements/[id]",
            "Is the total right?",
        ])
            expect(withoutQuery(text)).toBe(text);
    });
});

describe("scrub", () => {
    const item = (payload: unknown) =>
        ({
            type: "trace",
            payload,
            meta: {
                page: { url: "https://finchie.test/transactions?q=rent#x", id: "/transactions" },
                browser: {
                    name: "Safari",
                    version: "26.1",
                    os: "iOS 26.1",
                    mobile: true,
                    userAgent: "Mozilla/5.0 (iPhone…)",
                    brands: [{ brand: "Safari", version: "26" }],
                },
            },
        }) as unknown as TransportItem;
    const attribute = (key: string, stringValue: string) => ({ key, value: { stringValue } });

    it("sends the page without what was searched for, and the browser's name, version and system but not its user agent string", () => {
        const { meta } = scrub(item({}));
        expect(meta.page).toEqual({
            url: "https://finchie.test/transactions",
            id: "/transactions",
        });
        expect(meta.browser).toEqual({
            name: "Safari",
            version: "26.1",
            os: "iOS 26.1",
            mobile: true,
        });
    });

    it("strips a span's URL and drops its query, fragment and user agent attributes", () => {
        const span = (resource: unknown[], attributes: unknown[]) => ({
            resourceSpans: [
                {
                    resource: { attributes: resource },
                    scopeSpans: [{ spans: [{ name: "HTTP GET", attributes }] }],
                },
            ],
        });
        const sent = scrub(
            item(
                span(
                    [attribute("user_agent.original", "Mozilla/5.0")],
                    [
                        attribute("http.url", "https://finchie.test/api/transactions?query=rent"),
                        attribute("url.full", "https://finchie.test/api/transactions?query=rent"),
                        attribute("url.query", "query=rent"),
                        attribute("url.fragment", "line-3"),
                        attribute("http.user_agent", "Mozilla/5.0"),
                        attribute("http.method", "GET"),
                    ],
                ),
            ),
        );
        expect(sent.payload).toEqual(
            span(
                [],
                [
                    attribute("http.url", "https://finchie.test/api/transactions"),
                    attribute("url.full", "https://finchie.test/api/transactions"),
                    attribute("http.method", "GET"),
                ],
            ),
        );
    });

    it("strips URLs inside logged and thrown messages", () => {
        const stacktrace = {
            frames: [{ filename: "https://finchie.test/_app/immutable/a.js", lineno: 1 }],
        };
        expect(
            scrub(
                item({
                    type: "Error",
                    value: "fetch /api/documents?query=bill failed",
                    stacktrace,
                }),
            ).payload,
        ).toEqual({ type: "Error", value: "fetch /api/documents failed", stacktrace });
    });
});

describe("reportError", () => {
    const app = { version: "1.0.0", dev: false };
    const collector = "https://collector.test/collect/key";

    // A fresh module each time: what it keeps (the SDK, errors waiting for it) is per page load.
    async function telemetry() {
        vi.resetModules();
        return await import("./telemetry");
    }

    function thrown(fn: () => never): unknown {
        try {
            fn();
        } catch (caught) {
            return caught;
        }
    }

    beforeEach(() => pushError.mockClear());

    it("keeps what fails before the SDK is in and sends it once it is", async () => {
        const { reportError, startTelemetry } = await telemetry();
        const early = new Error("the ledger did not load");
        reportError(early);
        expect(pushError).not.toHaveBeenCalled();
        await startTelemetry(collector, app);
        expect(pushError).toHaveBeenCalledExactlyOnceWith(early);
    });

    it("keeps no more than 20 while waiting", async () => {
        const { reportError, startTelemetry } = await telemetry();
        for (let i = 0; i < 25; i++) reportError(new Error(`failure ${i}`));
        await startTelemetry(collector, app);
        expect(pushError).toHaveBeenCalledTimes(20);
    });

    it("loads nothing when the deployment names no collector, and drops what it kept", async () => {
        const { reportError, startTelemetry } = await telemetry();
        reportError(new Error("the ledger did not load"));
        await expect(startTelemetry(undefined, app)).resolves.toBeUndefined();
        await expect(startTelemetry("", app)).resolves.toBeUndefined();
        await startTelemetry(collector, app);
        expect(pushError).not.toHaveBeenCalled();
    });

    it("sends a failure once, however many places catch it", async () => {
        const { reportError, startTelemetry } = await telemetry();
        await startTelemetry(collector, app);
        const failure = new Error("the ledger did not load");
        reportError(failure);
        reportError(failure);
        expect(pushError).toHaveBeenCalledTimes(1);
    });

    it("leaves out a load's redirect and the API's 4xx, and names a 5xx by its status", async () => {
        const { reportError, startTelemetry } = await telemetry();
        await startTelemetry(collector, app);
        reportError(thrown(() => redirect(307, "/transactions?page=3")));
        reportError(thrown(() => error(404, "statement 9 is not there")));
        reportError(thrown(() => error(500, "database unreachable")));
        expect(pushError).toHaveBeenCalledExactlyOnceWith(
            new Error("HTTP 500: database unreachable"),
        );
    });
});
