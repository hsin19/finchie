import { describe, expect, it } from "vite-plus/test";
import type { UnitFlow } from "#lib/api/client.js";
import { cashflowMonths, monthFlows, otherUnits, reportedThrough, yearFlow } from "./cashflow";
import { reported } from "./test/fixtures.js";

const flow = (unit: string, received: string, spent: string): UnitFlow => ({
    unit,
    received,
    spent,
    moved: "0",
    movedCount: 0,
});

it("shows the last twelve months, oldest first, this one last", () => {
    const months = cashflowMonths("2026-11");
    expect(months).toHaveLength(12);
    expect([months[0], months.at(-1)]).toEqual(["2025-12", "2026-11"]);
});

describe("reportedThrough", () => {
    it("is the oldest newest balance of the deposit accounts and cards", () => {
        const accounts = [
            reported(1, "2026-09-30"),
            reported(2, "2026-11-01", { kind: "credit_card", side: "liability" }),
            reported(3, "2026-10-12"),
            // Neither spends nor receives: whatever they last reported.
            reported(4, "2026-08-31", { kind: "securities" }),
            reported(5, "2026-01-01", { kind: "exchange" }),
        ];
        expect(reportedThrough(accounts, "2026-11-13")).toBe("2026-09-30");
    });

    it("waits for no account the owner said not to look at again yet, that is overdue, or that the owner keeps", () => {
        const accounts = [
            reported(1, "2026-10-31"),
            // Excused for years, its old balance would hold every month back.
            reported(2, "2026-08-04", { checkAgainOn: "2030-01-01", excused: true }),
            reported(3, "2026-08-01", { overdue: true }),
            reported(4, "2026-01-01", { institution: "owner" }),
        ];
        expect(reportedThrough(accounts, "2026-11-13")).toBe("2026-10-31");
        expect(reportedThrough([], "2026-11-13")).toBeUndefined();
    });
});

describe("monthFlows", () => {
    it("takes each month's base currency, complete once every source reported past its end", () => {
        // October has no line: no month of its own.
        const flows = monthFlows(
            ["2026-09", "2026-10"],
            [
                {
                    month: "2026-09",
                    flows: [flow("TWD", "80766", "-95707"), flow("USD", "3.89", "0")],
                },
            ],
            "TWD",
            "2026-09-30",
        );
        expect(flows).toEqual([
            { month: "2026-09", received: "80766", spent: "-95707", net: "-14941", complete: true },
            { month: "2026-10", received: "0", spent: "0", net: "0", complete: false },
        ]);
    });

    it("names every unit but the base one that moved at all", () => {
        expect(
            otherUnits(
                [flow("JPY", "0.00", "0.00"), flow("TWD", "1", "-1"), flow("USD", "9.69", "-9.00")],
                "TWD",
            ),
        ).toEqual([{ unit: "USD", received: "9.69", spent: "-9.00" }]);
    });

    it("adds up the year's months only", () => {
        const months = monthFlows(
            ["2025-12", "2026-01", "2026-02"],
            [
                { month: "2025-12", flows: [flow("TWD", "92071", "-76753")] },
                { month: "2026-01", flows: [flow("TWD", "81399", "-36170")] },
                { month: "2026-02", flows: [flow("TWD", "336902", "-60829")] },
            ],
            "TWD",
        );
        expect(yearFlow(months, "2026")).toEqual({
            received: "418301",
            spent: "-96999",
            net: "321302",
            months: 2,
        });
    });
});
