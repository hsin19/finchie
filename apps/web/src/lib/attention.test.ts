import { expect, it } from "vite-plus/test";
import type { Account, Notification } from "#lib/api/client.js";
import { needs, notificationHref } from "./attention";
import { account, notification as note, shortfall } from "./test/fixtures.js";

const savings = shortfall.account!;
const need = (notifications: Notification[], accounts: Account[] = []) =>
    needs({ notifications, accounts, today: "2026-11-13", base: "TWD" });

it("needs nothing at all while all is well, nor for what the owner handled or what resolved by itself", () => {
    expect(need([])).toEqual([]);
    expect(
        need([
            { ...shortfall, handledAt: "2026-11-13T02:00:00Z" },
            { ...shortfall, id: 11, resolvedAt: "2026-11-13T03:00:00Z" },
        ]),
    ).toEqual([]);
});

it("puts what may not be paid first, then documents, gaps, quiet sources, and lapsing points, each naming what it is about", () => {
    const found = need([
        note(5, "lapsing", {
            account: { id: 3, institution: "esun", kind: "points", label: "點數" },
            lapsing: {
                unit: "小樹點",
                amount: "1200",
                by: "2026-12-31",
                estimated: false,
                soon: true,
            },
        }),
        note(4, "overdue", { account: { ...savings, id: 2 }, newest: "2026-08-04" }),
        note(3, "gap", {
            account: savings,
            gap: { unit: "TWD", from: "2026-08-31", to: "2026-09-30", unseen: "-200" },
        }),
        note(6, "gap", {
            account: savings,
            gap: { unit: "USD", from: "2026-08-31", to: "2026-09-30", unseen: "5" },
        }),
        note(2, "document", {
            document: { id: 7, filename: "bill.eml", status: "failed", failure: "locked" },
        }),
        note(8, "document", { document: { id: 8, filename: "card.eml", status: "needs_review" } }),
        shortfall,
    ]);
    expect(
        found.map((n) => [
            n.kind,
            n.text,
            n.href,
            n.ids,
            n.names.map((x) => `${x.text} ${x.href} ${x.ids.join()}`),
        ]),
    ).toEqual([
        [
            "shortfall",
            "1 個帳戶可能不夠扣卡費：照最新對帳單的餘額算，之後轉進來的還看不到",
            "/accounts",
            [10],
            [
                "玉山 臺幣活存 差 2,000（10/31 餘額 5,000，要扣 滙豐 11/09 3,000 + 玉山 11/23 4,000） /accounts/1 10",
            ],
        ],
        [
            "document",
            "2 份文件要處理：1 份對不起來、1 份解析失敗",
            "/documents?show=todo",
            [2, 8],
            [],
        ],
        [
            "gap",
            "1 個帳戶的餘額接不起來：多半是少了一期對帳單",
            "/accounts",
            [3, 6],
            ["玉山 臺幣活存 /accounts/1 3,6"],
        ],
        [
            "overdue",
            "1 個帳戶太久沒更新",
            "/accounts",
            [4],
            ["玉山 臺幣活存（101 天前） /accounts/2 4"],
        ],
        [
            "lapsing",
            "點數快到期",
            "/accounts",
            [5],
            ["玉山 點數 1,200 小樹點 12/31 前 /accounts/3 5"],
        ],
    ]);
});

it("lets the owner confirm an overdue account is current, as long from today as its source may take", () => {
    const overdue = note(4, "overdue", { account: { ...savings, id: 2 }, newest: "2026-08-04" });
    expect(need([overdue], [account({ id: 2, freshFor: 50 })])[0]!.names[0]!.confirm).toEqual({
        id: 2,
        checkAgainOn: "2027-01-02",
    });
    expect(need([overdue])[0]!.names[0]!.confirm).toBeUndefined();
});

it("looks into a notification on its account's page, its document's, or the list", () => {
    expect([
        notificationHref(shortfall),
        notificationHref(
            note(2, "document", { document: { id: 7, filename: "bill.eml", status: "failed" } }),
        ),
        notificationHref(note(3, "document")),
    ]).toEqual(["/accounts/1", "/documents/7", "/notifications"]);
});

it("says only the kind of document trouble there is", () => {
    expect(
        need([
            note(1, "document", {
                document: { id: 7, filename: "bill.eml", status: "needs_review" },
            }),
        ])[0]!.text,
    ).toBe("1 份文件要處理：1 份對不起來");
});
