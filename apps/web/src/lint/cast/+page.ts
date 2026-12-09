// What the rules for a route's +page.ts refuse (routes.test.ts): a load cast with `as`. Left out of `pnpm lint`.
import type { Load } from "@sveltejs/kit";

export const load = (() => ({})) as Load; // refused
