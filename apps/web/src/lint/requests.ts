// What no-restricted-globals refuses and lets through (rules.test.ts): each line marked as refused is
// reported, and no other. Left out of `pnpm lint`.
import { api } from "#lib/api/client.js";

export const requests = [
    () => fetch("/api/accounts"), // refused
    () => new XMLHttpRequest(), // refused
    () => api().GET("/api/accounts"),
];
