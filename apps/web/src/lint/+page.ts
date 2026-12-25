// What the rules for a route's +page.ts and +layout.ts refuse and let through (rules.test.ts): each line
// marked as refused is reported, and no other. Left out of `pnpm lint`.
import type { Load } from "@sveltejs/kit";

export const ssr = false;
export const _limit = 50;
export const RECENT_LIMIT = 200; // refused
export function helper(): void {} // refused
export class Store { // refused
    kept = 0;
}
const other = 2;
export { other }; // refused
export { other as _other };
export type Shown = { limit: number; };
// @ts-expect-error -- erasableSyntaxOnly refuses any enum; the rule, one a route exports.
export enum Kind { // refused
    A,
}
export default {}; // refused
export * from "#lib/numbers.js"; // refused
export type * from "#lib/numbers.js";

// A load of its own that is no export of the route's.
function _check(): boolean {
    const load: boolean = true;
    return load;
}

export const load = (() => ({ limit: _limit })) satisfies Load;
