// What the rules for a route's +layout.ts refuse (routes.test.ts): an annotated load. Left out of `pnpm lint`.
import type { Load } from "@sveltejs/kit";

export const load: Load = () => ({}); // refused
