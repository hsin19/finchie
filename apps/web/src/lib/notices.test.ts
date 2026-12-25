import { expect, it } from "vite-plus/test";
import { describe, pushText } from "./notices";
import { notification as note, shortfall } from "./test/fixtures.js";

const today = "2026-11-13";

it("says what each notification is, without its account, a day of another year with its year", () => {
    const said = (n: ReturnType<typeof note>) => describe(n, today, "TWD");
    expect(
        said(note(1, "document", { document: { id: 7, filename: "bill.eml", status: "failed" } })),
    ).toBe("bill.eml：解析失敗");
    expect(
        said(
            note(2, "gap", {
                gap: { unit: "TWD", from: "2026-08-31", to: "2026-09-30", unseen: "-200" },
            }),
        ),
    ).toBe("TWD 08/31 到 09/30 之間有 -200 沒有交易說明");
    expect(
        said(
            note(5, "gap", {
                gap: { unit: "USD", from: "2022-01-31", to: "2025-10-31", unseen: "5" },
            }),
        ),
    ).toBe("USD 2022/01/31 到 2025/10/31 之間有 +5 沒有交易說明");
    expect(said(note(3, "overdue", { newest: "2026-08-04" }))).toBe("101 天前的餘額");
    expect(
        said(
            note(4, "lapsing", {
                lapsing: {
                    unit: "e point",
                    amount: "28",
                    by: "2026-12-31",
                    estimated: true,
                    soon: true,
                },
            }),
        ),
    ).toBe("28 e point 12/31 前（推算）");
});

it("titles a push by what it is about and says it as the app does", () => {
    expect(pushText({ base: "TWD", notification: shortfall }, today)).toEqual({
        title: "扣款可能不夠",
        body: "玉山 臺幣活存 差 2,000（10/31 餘額 5,000，要扣 滙豐 11/09 3,000 + 玉山 11/23 4,000）",
        tag: "notification-10",
    });
});

it("names the document, not an account, in a push for a document", () => {
    expect(
        pushText(
            {
                base: "TWD",
                notification: note(8, "document", {
                    document: { filename: "bill.eml", status: "failed" },
                }),
            },
            today,
        ).body,
    ).toBe("bill.eml：解析失敗");
});

it("says a push without a notification is a test", () => {
    expect(pushText({ base: "TWD" }, today)).toMatchObject({ title: "Finchie", tag: "test" });
});
