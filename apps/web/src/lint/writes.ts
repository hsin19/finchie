// What no-restricted-imports refuses outside change() (rules.test.ts): the API's writing methods. Left out of
// `pnpm lint`.
import {
    api,
    writer, // refused
} from "#lib/api/client.js";
import { change } from "#lib/api/mutations.js";

export const reads = () => api().GET("/api/accounts");
export const unseen = () =>
    writer().DELETE("/api/units/{id}/price", { params: { path: { id: 1 } } });
export const seen = () =>
    change((api) => api.DELETE("/api/units/{id}/price", { params: { path: { id: 1 } } }));
