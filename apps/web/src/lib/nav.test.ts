import { describe, expect, it } from "vite-plus/test";
import { carriedLinks, entityKey, monthHref } from "./nav";

describe("carriedLinks", () => {
    const carried = (routeId: string, query: string) =>
        carriedLinks(routeId, new URLSearchParams(query));

    it("takes a month's bill to the transactions on it, and the transactions of a closing month back to that month's bill", () => {
        expect(carried("/statements", "m=2026-10")).toEqual({
            statements: "/statements?m=2026-10",
            transactions: "/transactions?closing=2026-10",
        });
        expect(carried("/transactions", "closing=2026-10&kind=purchase")).toEqual({
            statements: "/statements?m=2026-10",
            transactions: "/transactions?closing=2026-10",
        });
        expect(carried("/transactions", "m=all&closing=2026-10")).toEqual({
            statements: "/statements?m=2026-10",
            transactions: "/transactions?m=all&closing=2026-10",
        });
    });

    it("keeps a month of transactions only where it means the same", () => {
        expect(carried("/transactions", "m=2026-10&q=uber")).toEqual({
            statements: "/statements",
            transactions: "/transactions?m=2026-10",
        });
    });

    it("carries nothing from other pages, or without a month", () => {
        const none = { statements: "/statements", transactions: "/transactions" };
        expect([
            carried("/statements", "all"),
            carried("/statements/[id]", "line=4"),
            carried("/", ""),
        ]).toEqual([none, none, none]);
    });
});

it("switches month keeping the transactions page's other filters, from its first page, and opens the month's bill from anywhere else", () => {
    expect(
        monthHref(
            "/transactions",
            new URLSearchParams("m=2026-09&kind=purchase&page=3"),
            "2026-10",
        ),
    ).toBe("/transactions?kind=purchase&m=2026-10");
    expect(monthHref("/accounts", new URLSearchParams("sort=bank"), "2026-10")).toBe(
        "/statements?m=2026-10",
    );
});

it("keys a page by the entity it shows, not by its query", () => {
    expect(entityKey({ id: "7" })).not.toBe(entityKey({ id: "9" }));
    expect(entityKey({ id: "7" })).toBe(entityKey({ id: "7" }));
    expect(entityKey({})).toBe("");
    expect(entityKey({ b: "2", a: "1" })).toBe(entityKey({ a: "1", b: "2" }));
});
