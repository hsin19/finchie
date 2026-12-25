import { describe, expect, it } from "vite-plus/test";
import { line } from "./test/fixtures.js";
import { signTone } from "./tone";
import {
    amountText,
    amountTone,
    byDay,
    counterpartLink,
    dayTotal,
    original,
    rate,
    unitSuffix,
} from "./transactions";

describe("a transaction's row", () => {
    it("shows the amount from the owner's side, colored by what it is", () => {
        const purchase = line({ amount: "100", flow: "-100" });
        expect(amountText(purchase)).toBe("-100");
        expect(amountTone(purchase)).toBe("text-ink");
        expect(amountTone(line({ kind: "refund", amount: "-100", flow: "100" }))).toBe("text-pos");
        expect(amountTone(line({ kind: "payment", amount: "-500", flow: "500" }))).toBe(
            "text-mute",
        );
        expect(amountTone(line({ kind: "annual_fee", amount: "1800", flow: "-1800" }))).toBe(
            "text-neg",
        );
        // A gain or loss.
        expect(["-1", "0", "1"].map(signTone)).toEqual(["text-neg", "text-dim", "text-pos"]);
    });

    it("names a unit only when it is not the base currency, and shows the foreign amount and the rate applied", () => {
        expect([unitSuffix({ unit: "TWD" }, "TWD"), unitSuffix({ unit: "USD" }, "TWD")]).toEqual([
            "",
            "USD",
        ]);
        const fx = { amount: "321", originalAmount: "10", originalCurrency: "USD" };
        expect(original(fx)).toBe("USD 10");
        expect(rate(fx, "TWD")).toBe("32.10 TWD / USD");
        expect(rate({ amount: "1" }, "TWD")).toBeUndefined();
    });

    it("groups lines by day and adds each day up", () => {
        const items = [
            line({ id: 1, flow: "-100" }),
            line({ id: 2, flow: "-20" }),
            line({ id: 3, transactionDate: "2026-10-07", flow: "-5" }),
        ];
        expect(byDay(items).map((d) => [d.date, d.items.length])).toEqual([
            ["2026-10-08", 2],
            ["2026-10-07", 1],
        ]);
        expect(dayTotal(items.slice(0, 2), "TWD")).toBe("-120");
    });

    it("links where a transfer's money went", () => {
        const at = { id: 4, statementId: 2, date: "2026-10-01" };
        expect(
            counterpartLink({
                ...at,
                accountKind: "deposit",
                institution: "esun",
                accountId: 7,
                accountName: "臺幣活存",
            }),
        ).toEqual({ href: "/accounts/7", text: "玉山 臺幣活存" });
        expect(counterpartLink({ ...at, accountKind: "credit_card", institution: "hsbc" })).toEqual(
            { href: "/statements/2?line=4", text: "滙豐 信用卡帳單" },
        );
        // A card account is listed now (ADR 0022), but a payment still leads to the bill's line.
        expect(
            counterpartLink({
                ...at,
                accountKind: "credit_card",
                institution: "hsbc",
                accountId: 12,
            }).href,
        ).toBe("/statements/2?line=4");
        // An exchange's deposit, which no statement reports (ADR 0018): its account.
        expect(
            counterpartLink({
                id: 9,
                date: "2026-01-21",
                accountKind: "exchange",
                institution: "max",
                accountId: 30,
            }),
        ).toEqual({ href: "/accounts/30", text: "MAX" });
    });
});
