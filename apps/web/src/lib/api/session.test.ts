import { describe, expect, it } from "vite-plus/test";
import { reloader, signedOut, withSession } from "./session.js";

/** What fetch gives for a redirect it was told not to follow: no status, no body. */
const redirected = { type: "opaqueredirect", status: 0, ok: false } as Response;

it("reads a redirect or a 401 as no session, and any other answer as it is", () => {
    const answered = (status: number) => new Response(null, { status });
    expect([redirected, answered(401), answered(200), answered(500)].map(signedOut)).toEqual([
        true,
        true,
        false,
        false,
    ]);
});

describe("withSession", () => {
    /** A fetch that answers `response`, and how often it asked to sign in again, which `signIn` says it did. */
    function session(response: Response, signIn = true) {
        const asked = { signIns: 0 };
        return {
            asked,
            fetch: withSession(
                () => Promise.resolve(response),
                () => (asked.signIns++, signIn),
            ),
        };
    }

    /** Whether a promise is still pending once everything already queued has run. */
    async function pending(promise: Promise<unknown>): Promise<boolean> {
        const nothing = Symbol();
        return (
            (await Promise.race([
                promise,
                new Promise((done) => setTimeout(() => done(nothing))),
            ])) === nothing
        );
    }

    it("passes an answer through while signed in", async () => {
        const response = new Response("{}", { status: 200 });
        const { asked, fetch } = session(response);
        expect(await fetch("/api/statements")).toBe(response);
        expect(asked.signIns).toBe(0);
    });

    it("signs in again when a read finds the session gone, and never answers the page that is leaving", async () => {
        const { asked, fetch } = session(redirected);
        expect(await pending(fetch(new Request("http://finchie.test/api/statements")))).toBe(true);
        expect(asked.signIns).toBe(1);
    });

    it("answers a read 401 when signing in again did not help", async () => {
        const response = await session(redirected, false).fetch("/api/statements");
        expect(response.status).toBe(401);
        expect(await response.json()).toEqual({ message: "登入過期了：重新整理會重新登入" });
    });

    it("leaves the page alone when a change finds the session gone, so a draft survives", async () => {
        const { asked, fetch } = session(redirected);
        expect(
            (await fetch(new Request("http://finchie.test/api/accounts/7", { method: "PATCH" })))
                .status,
        ).toBe(401);
        expect((await fetch("/api/accounts", { method: "POST" })).status).toBe(401);
        expect(asked.signIns).toBe(0);
    });

    it("keeps what the backend said when it is the one refusing", async () => {
        const refused = new Response('{"message":"invalid access token"}', { status: 401 });
        expect(await session(refused, false).fetch("/api/statements")).toBe(refused);
    });
});

describe("reloader", () => {
    function setup() {
        const state = { now: 1_000_000, reloads: 0, stored: new Map<string, string>() };
        const storage = {
            getItem: (key: string) => state.stored.get(key) ?? null,
            setItem: (key: string, value: string) => void state.stored.set(key, value),
        };
        // A new one for each page: the one a reload gives starts afresh.
        const page = () =>
            reloader({
                now: () => state.now,
                storage: () => storage,
                reload: () => state.reloads++,
            });
        return { state, page };
    }

    it("reloads once, however many requests ask while the page leaves", () => {
        const { state, page } = setup();
        const signIn = page();
        expect([signIn(), signIn(), signIn()]).toEqual([true, true, true]);
        expect(state.reloads).toBe(1);
    });

    it("does not reload again when the page it just reloaded is still signed out, but does for a session that ends later", () => {
        const { state, page } = setup();
        page()();
        state.now += 5_000;
        // The reload came back, and its first request is refused again.
        expect(page()()).toBe(false);
        expect(state.reloads).toBe(1);
        state.now += 55_000;
        expect(page()()).toBe(true);
        expect(state.reloads).toBe(2);
    });

    it("takes a reload stamped in the future as old, not as a reason to wait for the clock", () => {
        const { state, page } = setup();
        page()();
        state.now -= 3_600_000;
        expect(page()()).toBe(true);
    });

    it("does not reload where it cannot remember having done so", () => {
        let reloads = 0;
        const signIn = reloader({
            storage: () => {
                throw new Error("storage is blocked");
            },
            reload: () => reloads++,
        });
        expect(signIn()).toBe(false);
        expect(reloads).toBe(0);
    });
});
