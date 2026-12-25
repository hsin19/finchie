import { expect, it } from "vite-plus/test";
import { isTransfer, netByUnit } from "./flows";

it("counts a linked line or a card payment as a transfer", () => {
    const counterpart = {
        id: 1,
        statementId: 1,
        date: "2026-09-25",
        accountKind: "deposit",
        institution: "taishin",
    } as const;
    expect([
        isTransfer({ kind: "payment" }),
        isTransfer({ kind: "other", counterpart }),
        isTransfer({ kind: "other" }),
    ]).toEqual([true, true, false]);
});

it("adds up each unit apart, TWD first, leaving transfers out", () => {
    expect(
        netByUnit(
            [
                { accountKind: "deposit", kind: "other", flow: "50", unit: "USD" },
                { accountKind: "credit_card", kind: "purchase", flow: "-289", unit: "TWD" },
                { accountKind: "deposit", kind: "other", flow: "60000", unit: "TWD" },
                { accountKind: "credit_card", kind: "payment", flow: "500", unit: "TWD" },
                // Shares bought, points earned: no money.
                { accountKind: "securities", kind: "buy", flow: "1000", unit: "範例電子" },
                { accountKind: "points", kind: "earn", flow: "64", unit: "範例點數" },
            ],
            "TWD",
        ),
    ).toEqual([
        { unit: "TWD", amount: "59711" },
        { unit: "USD", amount: "50" },
    ]);
});
