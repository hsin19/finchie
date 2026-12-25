// The API's records for tests: every field the API requires at a plain value, with the test's own over them.

import type {
    Account,
    Balance,
    Notification,
    NotificationKind,
    Statement,
    Transaction,
} from "#lib/api/client.js";

export const account = (fields: Partial<Account> = {}): Account => ({
    id: 1,
    institution: "esun",
    kind: "deposit",
    side: "asset",
    number: "",
    balances: [],
    continuity: "checked",
    gaps: [],
    expiries: [],
    overdue: false,
    excused: false,
    freshFor: 50,
    ...fields,
});

/** An account whose newest balance is of `asOf`. */
export const reported = (id: number, asOf: string, fields: Partial<Account> = {}): Account =>
    account({ id, balances: [balance("TWD", "1", undefined, asOf)], ...fields });

export const balance = (
    unit: string,
    amount: string,
    worth?: string,
    asOf = "2026-09-30",
): Balance => ({ unit, asOf, amount, worth });

export const statement = (fields: Partial<Statement> = {}): Statement => ({
    id: 0,
    documentId: 0,
    institution: "esun",
    closingDate: "2026-10-07",
    dueDate: fields.closingDate ?? "2026-10-07",
    currency: "TWD",
    totalDue: "0",
    transactionCount: 0,
    balanced: true,
    checks: [],
    ...fields,
});

export const notification = (
    id: number,
    kind: NotificationKind,
    fields: Partial<Notification> = {},
): Notification => ({ id, kind, raisedAt: "2026-11-13T01:00:00Z", ...fields });

/** A deposit account whose balance of 5,000 does not cover the 7,000 of two card bills to come out of it. */
export const shortfall = notification(10, "shortfall", {
    account: { id: 1, institution: "esun", kind: "deposit", label: "臺幣活存" },
    shortfall: {
        unit: "TWD",
        asOf: "2026-10-31",
        balance: "5000",
        owed: "7000",
        lacks: "2000",
        debits: [
            {
                statementId: 1,
                institution: "hsbc",
                dueDate: "2026-11-09",
                unit: "TWD",
                amount: "3000",
            },
            {
                statementId: 2,
                institution: "esun",
                dueDate: "2026-11-23",
                unit: "TWD",
                amount: "4000",
            },
        ],
    },
});

export const line = (fields: Partial<Transaction> = {}): Transaction => ({
    id: 1,
    statementId: 1,
    institution: "esun",
    transactionDate: "2026-10-08",
    description: "",
    kind: "purchase",
    amount: "100",
    flow: "-100",
    unit: "TWD",
    accountKind: "credit_card",
    ...fields,
});
