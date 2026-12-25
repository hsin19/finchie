// What no-restricted-syntax refuses of dates and lets through (rules.test.ts): each line marked as refused is
// reported, and no other. Left out of `pnpm lint`.
import { today } from "#lib/dates.js";

const asOf = new Date("2026-11-09T20:00:00Z");
export const days = [
    new Date().toISOString().slice(0, 10), // refused
    asOf.getDate(), // refused
    asOf.toLocaleDateString("sv-SE"), // refused
    asOf.toISOString(),
    today(),
    Date.now(),
];
