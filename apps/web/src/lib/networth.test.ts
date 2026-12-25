import { describe, expect, it } from "vite-plus/test";
import type { NetWorthPoint } from "#lib/api/client.js";
import { behindNote, netWorthChange, overdueBehind, trendColumns, trendQuery } from "./networth";
import { reported } from "./test/fixtures.js";

const point = (on: string, net: string, fields: Partial<NetWorthPoint> = {}): NetWorthPoint => ({
    on,
    assets: "0",
    liabilities: "0",
    net,
    unvalued: 0,
    complete: true,
    behind: [],
    ...fields,
});

it("names only the accounts behind the figure that are overdue, however old one not behind is", () => {
    // A statement that closed last month is behind today as a matter of course; one 60 days old is overdue.
    const accounts = [
        reported(1, "2026-09-12", { overdue: true }),
        reported(2, "2026-10-31"),
        reported(3, "2026-10-31"),
    ];
    expect(overdueBehind({ behind: [3, 1] }, accounts, "2026-11-11")).toEqual([accounts[0]]);
    expect(overdueBehind({ behind: [2, 3] }, accounts, "2026-11-11")).toEqual([]);
    expect(overdueBehind({ behind: [] }, accounts, "2026-11-11")).toEqual([]);
});

describe("behindNote", () => {
    const accounts = [
        reported(1, "2026-10-31", { institution: "cathay", name: "薪轉" }),
        reported(2, "2026-10-31", { name: "活存" }),
        reported(3, "2026-10-31", { name: "外幣" }),
        reported(4, "2026-10-31", { name: "定存" }),
    ];

    it("names the accounts, in the order given, when there are at most three", () => {
        expect(behindNote([1], accounts)).toBe("估計：國泰 薪轉 還沒回報到這天");
        expect(behindNote([3, 1, 2], accounts)).toBe(
            "估計：玉山 外幣、國泰 薪轉、玉山 活存 還沒回報到這天",
        );
    });

    it("gives the count when there are more than three, or the page does not know one of them, rather than leave it out", () => {
        expect(behindNote([1, 2, 3, 4], accounts)).toBe("估計：還有 4 個帳戶沒回報到這天");
        expect(behindNote([1, 9], accounts)).toBe("估計：還有 2 個帳戶沒回報到這天");
        expect(behindNote([9], accounts)).toBe("估計：還有 1 個帳戶沒回報到這天");
        // None given.
        expect(behindNote([], accounts)).toBe("估計：還有帳戶沒回報到這天");
    });
});

it("asks for the month ends of the last year, and today", () => {
    expect(trendQuery("2026-11-11")).toEqual({
        from: "2025-12-01",
        to: "2026-11-11",
        step: "month",
    });
});

describe("trendColumns", () => {
    it("stands columns on a zero line, up for a positive net and down for a negative one", () => {
        const { columns, zero } = trendColumns([
            point("2026-09-30", "300"),
            point("2026-10-31", "-100", { complete: false }),
        ]);
        expect(zero).toBe(25);
        expect(columns.map((c) => [c.bottom, c.height, c.negative])).toEqual([
            [25, 75, false],
            [0, 25, true],
        ]);
        expect(columns[1]!.point.complete).toBe(false);
    });

    it("keeps a flat line at the bottom when everything is zero", () => {
        expect(trendColumns([point("2026-10-31", "0")])).toEqual({
            columns: [{ point: point("2026-10-31", "0"), bottom: 0, height: 0, negative: false }],
            zero: 0,
        });
    });
});

it("changes by the last point less the one before, none when the two valued a different number of accounts or there are not two", () => {
    expect(
        netWorthChange([
            point("2026-09-30", "900"),
            point("2026-10-31", "1000"),
            point("2026-11-13", "1250.50"),
        ]),
    ).toBe("250.50");
    expect(
        netWorthChange([
            point("2026-10-31", "1000", { unvalued: 9 }),
            point("2026-11-13", "2000", { unvalued: 4 }),
        ]),
    ).toBeUndefined();
    expect(netWorthChange([point("2026-11-13", "2000")])).toBeUndefined();
});
