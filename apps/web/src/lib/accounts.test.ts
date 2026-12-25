import { describe, expect, it } from "vite-plus/test";
import type { Position } from "#lib/api/client.js";
import {
    accountPage,
    accountsHref,
    accountStatus,
    checkAgainDefault,
    daysAgo,
    describePrice,
    historyByDay,
    holdingsByWorth,
    isSmallAccount,
    lapsesSoon,
    leftOut,
    leftOutAccounts,
    listedBalances,
    readAccountsView,
    shownNumber,
    shownPositions,
    sortAccounts,
} from "./accounts.js";
import { account, balance, reported } from "./test/fixtures.js";

const worth = (id: number, worth?: string) => account({ id, worth });

describe("the accounts list", () => {
    it("sorts by worth either way, largest first, an account without a worth last and ties in bank order", () => {
        const accounts = [
            worth(1, "500"),
            worth(2),
            worth(3, "15124.5"),
            worth(4, "-300"),
            worth(5, "500"),
        ];
        expect(sortAccounts(accounts, "balance").map((a) => a.id)).toEqual([3, 1, 5, 4, 2]);
        expect(sortAccounts(accounts, "bank").map((a) => a.id)).toEqual([1, 2, 3, 4, 5]);
        // The largest debt first among liabilities.
        expect(
            sortAccounts([worth(1, "-500"), worth(2, "-23104"), worth(3)], "balance").map(
                (a) => a.id,
            ),
        ).toEqual([2, 1, 3]);
    });

    it("reads back as the view it links to, by worth unless asked for the bank order", () => {
        for (const view of [
            { sort: "bank", all: true },
            { sort: "balance", all: false },
            { sort: "balance", all: true },
        ] as const) {
            expect(
                readAccountsView(new URL(accountsHref(view), "https://finchie.test").searchParams),
            ).toEqual(view);
        }
        expect(accountsHref({ sort: "balance", all: false })).toBe("/accounts");
        expect(readAccountsView(new URLSearchParams("sort=nonsense")).sort).toBe("balance");
    });
});

describe("exchange holdings", () => {
    it("lists holdings by worth, those without a rate last", () => {
        const held = [
            balance("DUST", "3"),
            balance("USDT", "100", "3200"),
            balance("BTC", "0.1", "320000"),
            balance("AAA", "1"),
        ];
        expect(holdingsByWorth(held).map((b) => b.unit)).toEqual(["BTC", "USDT", "AAA", "DUST"]);
    });

    it("groups a snapshot history by day, newest first", () => {
        const history = [
            balance("BTC", "0", undefined, "2026-11-09"),
            balance("USDT", "500", undefined, "2026-11-09"),
            balance("BTC", "0.1", undefined, "2026-11-08"),
        ];
        expect(historyByDay(history)).toEqual([
            { asOf: "2026-11-09", balances: [history[0], history[1]] },
            { asOf: "2026-11-08", balances: [history[2]] },
        ]);
    });
});

describe("small accounts and balances", () => {
    const holding = (balances: ReturnType<typeof balance>[], worth?: string) =>
        account({ balances, worth });

    it("lists balances by worth, and only those of NT$1,000 or more when small ones are hidden", () => {
        const foreign = holding(
            [
                balance("EUR", "0", "0"),
                balance("JPY", "0", "0"),
                balance("USD", "9040.21", "296380.87"),
            ],
            "296380.87",
        );
        // A balance at 0 is none at all, whether small ones are hidden or not.
        expect(listedBalances(foreign, false).listed.map((b) => b.unit)).toEqual(["USD"]);
        const hidden = listedBalances(foreign, true);
        expect(hidden).toEqual({
            listed: [foreign.balances[2]],
            others: 0,
            othersAtMost: undefined,
            unpriced: 0,
        });
        expect(leftOut(hidden)).toBe("");
        // Dust worth nothing once rounded is not counted either.
        const dusty = holding(
            [balance("USD", "9040.21", "296380.87"), balance("PEPE", "1", "0.00")],
            "296380.87",
        );
        expect(leftOut(listedBalances(dusty, true))).toBe("");
    });

    it("lists the three largest and says the most any other is worth", () => {
        const coins = holding(
            [
                balance("BNB", "5.3", "121513.22"),
                balance("USDT", "97.5", "3193.38"),
                balance("ETH", "1", "73813.25"),
                balance("USDC", "231", "7589.22"),
                balance("SOL", "0.001", "3.68"),
                balance("TAO", "0.01"),
            ],
            "215889",
        );
        const view = listedBalances(coins, true);
        expect(view.listed.map((b) => b.unit)).toEqual(["BNB", "ETH", "USDC"]);
        expect(leftOut(view)).toBe("另 2 種 ≤ NT$3,193、1 種沒有價格");
        expect(listedBalances(coins, false).listed).toHaveLength(6);
    });

    it("lists nothing when no balance is known to reach NT$1,000, and says why", () => {
        // MAX: its own token has no rate; nothing tells what it is worth on its own.
        const max = holding(
            [
                balance("TWD", "0.27", "0.27"),
                balance("BTC", "0.00002639", "65.55"),
                balance("MAX", "570.12"),
            ],
            "4251.35",
        );
        const view = listedBalances(max, true);
        expect(view.listed).toEqual([]);
        expect(leftOut(view)).toBe("另 2 種 ≤ NT$66、1 種沒有價格");
        expect(leftOut(listedBalances(max, false))).toBe("");
    });

    it("lists the first few of an account with nothing to weigh by worth, such as points", () => {
        const view = listedBalances(
            holding([
                balance("小樹點(信用卡)", "3253"),
                balance("亞洲萬里通里數", "500"),
                balance("A", "1"),
                balance("B", "1"),
            ]),
            true,
        );
        expect(view.listed).toHaveLength(3);
        expect(leftOut(view)).toBe("另 1 種沒有價格");
    });

    it("counts an account as small under NT$1,000 either way, gaps or not, unless its worth is unknown", () => {
        expect(
            ["999.99", "-999.99", "1000", "-5000", undefined].map((w) =>
                isSmallAccount(worth(1, w)),
            ),
        ).toEqual([true, true, false, false, false]);
        const gap = { unit: "TWD", from: "2026-08-31", to: "2026-09-30", unseen: "1" };
        expect(isSmallAccount(account({ worth: "0", gaps: [gap] }))).toBe(true);
    });

    it("says of the small accounts left out how many and the most any of them is worth, either way", () => {
        expect(leftOutAccounts([worth(1, "120.40"), worth(2, "-873.60"), worth(3, "5")])).toBe(
            "另 3 個 ≤ NT$874",
        );
        // One worth nothing is none at all, as a balance at 0 is.
        expect(leftOutAccounts([worth(1, "0"), worth(2, "0.00")])).toBe("");
        expect(leftOutAccounts([])).toBe("");
    });
});

it("makes points that lapse within the days set stand out", () => {
    expect([
        lapsesSoon("2027-01-08", "2026-11-09", 60),
        lapsesSoon("2027-01-09", "2026-11-09", 60),
        lapsesSoon("2026-11-30", "2026-11-09", 14),
    ]).toEqual([true, false, false]);
});

describe("describePrice", () => {
    it("says what one unit comes to in NT$, where the price came from, and when it held", () => {
        expect(
            describePrice(
                "USD",
                {
                    asOf: "2026-11-06T16:00:00Z",
                    source: "fawaz",
                    quote: "TWD",
                    quoted: "32.8538370571241164",
                    twd: "32.8538370571241164",
                },
                "TWD",
            ),
        ).toBe("1 USD ≈ NT$32.85 · 匯率 2026-11-07");
        expect(
            describePrice(
                "範例電子",
                {
                    asOf: "2026-11-06T05:30:00Z",
                    source: "twse",
                    quote: "TWD",
                    quoted: "50.5",
                    twd: "50.5",
                },
                "TWD",
            ),
        ).toBe("1 範例電子 ≈ NT$50.50 · 證交所收盤 2026-11-06 13:30");
    });

    it("goes through the quote unit, or says it has no price in NT$", () => {
        expect(
            describePrice(
                "BGB",
                {
                    asOf: "2026-11-09T06:00:00Z",
                    source: "bitget",
                    quote: "USDT",
                    quoted: "0.85",
                    twd: "27.9325",
                },
                "TWD",
            ),
        ).toBe("1 BGB = 0.85 USDT ≈ NT$27.93 · Bitget 2026-11-09 14:00");
        expect(
            describePrice(
                "哩程",
                { asOf: "2026-11-09T06:00:00Z", source: "owner", quote: "EUR", quoted: "0.01" },
                "TWD",
            ),
        ).toBe("1 哩程 = 0.01 EUR（EUR 沒有新臺幣價格） · 自訂 2026-11-09 14:00");
    });
});

it("shows the owner's full number, else the source's, even where the source prints none", () => {
    expect(shownNumber({ number: "1234567***890", fullNumber: "1234567000890" })).toBe(
        "1234567000890",
    );
    expect(shownNumber({ number: "1234567***890" })).toBe("1234567***890");
    expect(shownNumber({ number: "", fullNumber: "MB-1234" })).toBe("MB-1234");
    expect(shownNumber({ number: "" })).toBe("");
});

describe("accountStatus", () => {
    const at = (asOf: string, fields: Parameters<typeof account>[0] = {}) =>
        account({
            balances: [
                balance("TWD", "1", undefined, "2026-08-31"),
                balance("USD", "1", undefined, asOf),
            ],
            ...fields,
        });

    it("counts the days since the newest balance, and says how long ago in words", () => {
        expect(accountStatus(at("2026-10-31"), "2026-11-10")).toMatchObject({
            asOf: "2026-10-31",
            days: 10,
            stale: false,
        });
        expect(accountStatus(account(), "2026-11-10")).toEqual({
            stale: false,
            excused: false,
            gaps: 0,
            checked: true,
        });
        expect([daysAgo(0), daysAgo(1), daysAgo(41)]).toEqual(["今天", "昨天", "41 天前"]);
    });

    it("is stale or excused as the backend works it out, and says until when it is excused", () => {
        expect(accountStatus(at("2026-08-04", { overdue: true }), "2026-11-13")).toMatchObject({
            days: 74,
            stale: true,
            excused: false,
        });
        expect(
            accountStatus(
                at("2026-08-04", { excused: true, checkAgainOn: "2027-01-02" }),
                "2026-11-13",
            ),
        ).toMatchObject({
            stale: false,
            excused: true,
            note: "確認過沒變 · 2027/01/02 再提醒",
        });
    });

    it("gives as long from today as the account's source may take, by default", () => {
        expect([
            checkAgainDefault({ freshFor: 50 }, "2026-11-13"),
            checkAgainDefault({ freshFor: 1 }, "2026-11-13"),
        ]).toEqual(["2027-01-02", "2026-11-14"]);
    });

    it("notes an account the owner keeps", () => {
        expect(
            accountStatus(reported(1, "2026-01-01", { institution: "owner" }), "2026-11-10"),
        ).toMatchObject({ stale: false, note: "手動" });
    });

    it("counts the gaps, and knows when there is nothing to check", () => {
        const gaps = [{ from: "2026-01-31", to: "2026-03-31", unit: "TWD", unseen: "5" }];
        expect(accountStatus(at("2026-11-01", { gaps }), "2026-11-10")).toMatchObject({
            gaps: 1,
            checked: true,
        });
        expect(
            accountStatus(at("2026-11-10", { continuity: "unknown" }), "2026-11-10").checked,
        ).toBe(false);
    });
});

describe("accountPage", () => {
    it("shows each kind its own parts", () => {
        expect(accountPage({ kind: "deposit", institution: "esun" })).toMatchObject({
            headline: "balances",
            lines: { trade: false },
            history: "statements",
            form: false,
        });
        expect(accountPage({ kind: "securities", institution: "skis" })).toMatchObject({
            headline: "worth",
            positions: true,
            lines: { trade: true },
        });
        // Its lines are the money it took from a bank or gave one (ADR 0018).
        expect(accountPage({ kind: "exchange", institution: "max" })).toMatchObject({
            headline: "worth",
            holdings: true,
            lines: { trade: false },
            history: "days",
        });
        expect(accountPage({ kind: "points", institution: "esun" })).toMatchObject({
            expiring: true,
            gaps: expect.stringContaining("過期") as unknown,
        });
        // A card account's bill lines, and why its balances are not joined up.
        expect(accountPage({ kind: "credit_card", institution: "hsbc" })).toMatchObject({
            lines: { trade: false },
            form: false,
            unchecked: expect.stringContaining("每期帳單") as unknown,
        });
    });

    it("gives an account the owner keeps, a loan's principal among them, a form and no lines", () => {
        expect(accountPage({ kind: "loan", institution: "owner" })).toMatchObject({
            form: true,
            lines: undefined,
            expiring: false,
        });
        expect(accountPage({ kind: "points", institution: "owner" })).toMatchObject({
            expiring: true,
            lines: undefined,
            form: true,
        });
    });

    it("shows shares and coins against what went into them, but not one the owner keeps", () => {
        const invested = (kind: Parameters<typeof accountPage>[0]["kind"], institution: string) =>
            accountPage({ kind, institution }).invested;
        // One kept by hand has no flows to tell what went in from what it made.
        expect([
            invested("securities", "skis"),
            invested("exchange", "max"),
            invested("deposit", "esun"),
            invested("exchange", "owner"),
        ]).toEqual([true, true, false, false]);
    });
});

it("lists the positions held, then those sold out with a known gain or loss", () => {
    const position = (unit: string, shares: string, realized?: string) =>
        ({ unit, shares, realized }) as Position;
    expect(
        shownPositions([
            position("A", "0", "120"),
            position("B", "100"),
            position("C", "0"),
            position("D", "0", "0"),
        ]).map((p) => p.unit),
    ).toEqual(["B", "A"]);
    expect(shownPositions(undefined)).toEqual([]);
});
