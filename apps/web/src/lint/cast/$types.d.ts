// What svelte-check imports for a +page.ts outside src/routes, which SvelteKit generates no types for.
export type PageLoad = import("@sveltejs/kit").Load;
