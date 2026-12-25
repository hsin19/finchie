// A month's bill is the statements that closed in it, one per bank. Its amount is what those
// statements say is due: for a card paid in full every month, that month's net charges.

import type {
    Account,
    KindTotal,
    Statement,
    Transaction,
    TransactionQuery,
    TransactionSearch,
} from "#lib/api/client.js";
import { type Month, monthOf, monthRange } from "#lib/dates.js";
import { sortInstitutions } from "#lib/institutions.js";
import {
    approx,
    formatAmount,
    multiply,
    negate,
    roundTo,
    roundWhole,
    sign,
    sum,
} from "#lib/money.js";

export function byClosingMonth(statements: readonly Statement[]): Map<Month, Statement[]> {
    return Map.groupBy(statements, (s) => monthOf(s.closingDate));
}

/** Months with at least one statement, newest first. */
export function closingMonths(statements: readonly Statement[]): Month[] {
    return [...byClosingMonth(statements).keys()].sort().reverse();
}

export function totalDue(statements: readonly Statement[]): string {
    return sum(statements.map((s) => s.totalDue));
}

export function closingRange(
    month: Month,
): Required<Pick<TransactionQuery, "closingFrom" | "closingTo">> {
    const { from, to } = monthRange(month);
    return { closingFrom: from, closingTo: to };
}

/** Banks that had a statement the month before `month` but none in it yet. */
export function pendingInstitutions(
    statements: readonly Statement[],
    month: Month,
    previous: Month,
): string[] {
    const months = byClosingMonth(statements);
    const issued = new Set((months.get(month) ?? []).map((s) => s.institution));
    const expected = new Set((months.get(previous) ?? []).map((s) => s.institution));
    return sortInstitutions([...expected].filter((i) => !issued.has(i)));
}

/** Percent change from `before` to `after`; undefined without a positive `before` to compare with. */
export function percentChange(after: string, before: string): number | undefined {
    const base = approx(before);
    return base > 0 ? ((approx(after) - base) / base) * 100 : undefined;
}

/**
 * Foreign transaction fees as a percent of overseas purchases, given purchase searches of all lines
 * and of overseas ones. Purchases count as printed (the kind facet), not as the search's sum, which
 * nets refunds and fees into them (ADR 0009): a booking refunded in full would leave its fee as 100%.
 */
export function fxFeeShare(
    all: TransactionSearch,
    overseas: TransactionSearch,
): { percent: number; of: string } | undefined {
    const fee = all.byKind.find((k) => k.kind === "foreign_transaction_fee")?.amount ?? "0";
    const purchases = overseas.byKind.find((k) => k.kind === "purchase")?.amount ?? "0";
    return approx(purchases) > 0
        ? { percent: (approx(fee) / approx(purchases)) * 100, of: purchases }
        : undefined;
}

export interface MonthBill {
    month: Month;
    total: string;
    /** Amount due per bank, in chart order; banks without a statement that month are left out. */
    parts: { institution: string; amount: string }[];
}

export function monthlyBills(
    statements: readonly Statement[],
    months: readonly Month[],
): MonthBill[] {
    const grouped = byClosingMonth(statements);
    return months.map((month) => {
        const closed = grouped.get(month) ?? [];
        const banks = sortInstitutions([...new Set(closed.map((s) => s.institution))]);
        const parts = banks.map((institution) => ({
            institution,
            amount: totalDue(closed.filter((s) => s.institution === institution)),
        }));
        return { month, total: totalDue(closed), parts };
    });
}

/**
 * What is still to pay: every bill due today or later that no deposit account has shown paid (a bill
 * autopaid before its due date is not still due, ADR 0016). Not what the accounts page owes, which is
 * each bank's newest unpaid bill, past due or not (the backend's net worth).
 */
export function dueBills(
    statements: readonly Statement[],
    today: string,
): { amount: string; next?: string; count: number } {
    const upcoming = statements.filter((s) => s.dueDate >= today && !s.paidOn);
    return {
        amount: totalDue(upcoming),
        next: upcoming.map((s) => s.dueDate).sort()[0],
        count: upcoming.length,
    };
}

export interface Reward {
    /** The cash rebates credited to the bills, as a positive amount, and how many lines. */
    cash: string;
    cashCount: number;
    /** The points they gave, by program in the order the lines come, and their worth in NT$ when the program has a price. */
    points: { unit: string; amount: string; worth?: string }[];
    /** Cash and the points that have a price, in NT$. */
    total: string;
}

/**
 * What a month's bills gave back: their cash rebates (`rebate`, printed negative, as credited), and the
 * points they report earned, by program (ADR 0019): what each program earned, campaigns and adjustments
 * included, points used left out. Points count at their program's newest price in NT$ (ADR 0020), from
 * whichever account holds the program; one without a price is listed, not counted.
 */
export function reward(
    rebate: KindTotal | undefined,
    pointLines: readonly Transaction[],
    accounts: readonly Account[],
): Reward {
    const cash = rebate ? negate(rebate.amount) : "0";
    const priceOf = new Map(
        accounts
            .flatMap((a) => a.balances)
            .flatMap((b) => (b.price?.twd === undefined ? [] : [[b.unit, b.price.twd] as const])),
    );
    const points: Reward["points"] = [];
    for (const [unit, lines] of Map.groupBy(
        pointLines.filter((l) => l.kind === "earn" || l.kind === "adjust"),
        (l) => l.unit,
    )) {
        const amount = sum(lines.map((l) => l.amount));
        if (sign(amount) === 0) continue;
        const twd = priceOf.get(unit);
        points.push(
            twd === undefined
                ? { unit, amount }
                : { unit, amount, worth: roundTo(multiply(amount, twd), 2) },
        );
    }
    return {
        cash,
        cashCount: rebate?.count ?? 0,
        points,
        total: sum([cash, ...points.flatMap((p) => p.worth ?? [])]),
    };
}

/** "2 筆現金回饋 · 點數 ≈ NT$575 · 800 e point 沒有價格", or why there is nothing. */
export function rewardText(r: Reward): string {
    const parts: string[] = [];
    if (r.cashCount > 0) parts.push(`${r.cashCount} 筆現金回饋`);
    if (r.points.some((p) => p.worth !== undefined))
        parts.push(
            `點數 ≈ NT$${formatAmount(roundWhole(sum(r.points.flatMap((p) => p.worth ?? []))))}`,
        );
    for (const p of r.points.filter((p) => p.worth === undefined))
        parts.push(`${formatAmount(p.amount, { signed: true })} ${p.unit} 沒有價格`);
    return parts.length > 0 ? parts.join(" · ") : "這期沒有回饋";
}
