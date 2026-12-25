// What finchie/no-number-from-string refuses and lets through (rules.test.ts): each line marked as
// refused is reported, and no other. Left out of `pnpm lint`.
import type { components } from "#lib/api/schema.js";
import { approx } from "#lib/money.js";
import { wholeNumber } from "#lib/numbers.js";

type Transaction = components["schemas"]["Transaction"];

export function figures(rows: Transaction[], page: string | null, stored: unknown): number[] {
    const [row] = rows;
    if (!row) return [];
    const { amount, balance } = row;
    return [
        rows.reduce((total, t) => total + Number(t.amount), 0), // refused
        parseFloat(amount), // refused
        Number.parseFloat(amount), // refused
        parseInt(amount, 10), // refused
        Number.parseInt(amount, 10), // refused
        +amount, // refused
        -amount, // refused
        new Number(balance ?? "0").valueOf(), // refused
        Number(stored), // refused
        Number(page), // refused
        approx(amount),
        wholeNumber(page),
        Number(rows.length > 1),
        -rows.length,
    ];
}
