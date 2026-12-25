import { describe, expect, it, vi } from "vite-plus/test";
import { api, ledgerApi, unwrap, writer } from "./client.js";

describe("unwrap", () => {
    it("takes a response with no content as done, and gives the body of one with one", () => {
        expect(() =>
            unwrap({
                data: undefined,
                response: new Response(null, { status: 204, statusText: "No Content" }),
            }),
        ).not.toThrow();
        expect(unwrap({ data: { id: 7 }, response: new Response(null, { status: 201 }) })).toEqual({
            id: 7,
        });
    });

    it("throws what the server said went wrong", () => {
        const response = new Response(null, { status: 400, statusText: "Bad Request" });
        expect(() =>
            unwrap({ error: { message: "only points accounts are kept by hand" }, response }),
        ).toThrow("only points accounts are kept by hand");
        expect(() => unwrap({ error: undefined, response })).toThrow("Bad Request");
    });
});

// Never called: each line only has to type-check, or fail to where it says so. If one of the errors stops
// happening, its @ts-expect-error is unused and fails the check instead.
function requests(): unknown[] {
    const client = writer();
    return [
        // @ts-expect-error a query parameter the API does not have (it is `query`), among ones it has
        client.GET("/api/transactions", { params: { query: { q: "rent", limit: 0 } } }),
        client.POST("/api/payees", {
            // @ts-expect-error a body field the API does not have
            body: { counterparty: "00442168037069", name: "房東", note: "rent" },
        }),
        // @ts-expect-error the path's own parameter is required
        client.GET("/api/accounts/{id}"),
        client.GET("/api/transactions", { params: { query: { query: "rent", limit: 0 } } }),
        client.GET("/api/settings", { signal: new AbortController().signal }),
        // @ts-expect-error pages and components only read: a change goes through change(), which reloads the ledger
        api().POST,
    ];
}

async function responses() {
    const { data } = await api().GET("/api/settings");
    // @ts-expect-error the answer is typed as the API's Settings, not any
    const wrong: number | undefined = data?.baseCurrency;
    const right: string | undefined = data?.baseCurrency;
    return [wrong, right];
}

it("types each request and answer by its path, so a key the API does not know, or a change outside change(), fails the type check", () => {
    expect(requests).toBeTypeOf("function");
    expect(responses).toBeTypeOf("function");
});

it("reads the ledger with the load's own fetch, and has it read again when the ledger changes", async () => {
    const depended: string[] = [];
    const requested: Request[] = [];
    vi.stubGlobal(
        "Request",
        class extends Request {
            constructor(input: string, init?: RequestInit) {
                super(new URL(input, "https://finchie.test"), init);
            }
        },
    );
    const fetch = (input: RequestInfo | URL) => {
        requested.push(input as Request);
        return Promise.resolve(Response.json([]));
    };
    const { data } = await ledgerApi({
        fetch,
        depends: (...deps) => void depended.push(...deps),
    }).GET("/api/accounts");
    vi.unstubAllGlobals();
    expect(data).toEqual([]);
    expect(requested.map((r) => r.url)).toEqual(["https://finchie.test/api/accounts"]);
    expect(depended).toEqual(["app:ledger"]);
});
