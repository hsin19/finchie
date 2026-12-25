import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import worker, { type Env } from "./index";

const env: Env = {
    FINCHIE_URL: "https://finchie.example.com",
    OWNER_EMAIL: "owner@gmail.com",
    ACCESS_CLIENT_ID: "client-id.access",
    ACCESS_CLIENT_SECRET: "client-secret",
};

const RAW = "From: Example Bank <statements@bank.example>\r\nSubject: Statement\r\n\r\nbody";

interface Mail {
    from?: string;
    headers?: HeadersInit;
    // How fetch answers the upload; by default Finchie takes it.
    fetch?: () => Promise<Response>;
    forward?: () => Promise<void>;
    env?: Env;
}

/** Runs the Worker on one mail, by default the owner's, and says what it did with it. */
async function receive(mail: Mail = {}) {
    const fetch = vi.fn<(url: URL, init: RequestInit) => Promise<Response>>(
        mail.fetch ?? (() => Promise.resolve(new Response("{}", { status: 201 }))),
    );
    vi.stubGlobal("fetch", fetch);
    const sent = {
        fetch,
        rejected: undefined as string | undefined,
        forwardedTo: undefined as string | undefined,
    };
    const message = {
        from: mail.from ?? "owner@gmail.com",
        to: "finchie@example.com",
        headers: new Headers(mail.headers ?? { subject: "x" }),
        raw: new Response(RAW).body!,
        rawSize: RAW.length,
        setReject(reason: string) {
            sent.rejected = reason;
        },
        forward:
            mail.forward ??
            ((to: string) => {
                sent.forwardedTo = to;
                return Promise.resolve();
            }),
        async reply() {},
    };
    await worker.email(message as unknown as ForwardableEmailMessage, mail.env ?? env);
    return sent;
}

afterEach(() => {
    vi.unstubAllGlobals();
});

describe("mailbox", () => {
    it("uploads mail forwarded by the owner, as an .eml with the service token", async () => {
        const { fetch, rejected } = await receive({
            from: "owner+caf_=finchie=example.com@gmail.com",
            headers: { subject: "Example Bank statement" },
        });

        expect(rejected).toBeUndefined();
        const [url, init] = fetch.mock.calls[0]!;
        expect(String(url)).toBe("https://finchie.example.com/api/documents");
        expect(init.method).toBe("POST");
        expect(init.headers).toMatchObject({
            "CF-Access-Client-Id": "client-id.access",
            "CF-Access-Client-Secret": "client-secret",
        });
        // Access answers a rejected service token with a redirect to its sign-in page, which a followed
        // redirect would turn into a 200 and the mail into one taken.
        expect(init.redirect).toBe("manual");
        const file = (init.body as FormData).get("file") as File;
        expect(file.name).toBe("Example Bank statement.eml");
        expect(await file.text()).toBe(RAW);
    });

    it("uploads mail whose subject does not decode", async () => {
        const { fetch, rejected } = await receive({ headers: { subject: "=?UTF-8?B?a?=" } });

        expect(rejected).toBeUndefined();
        expect(fetch).toHaveBeenCalledOnce();
    });

    it("passes Gmail's forwarding confirmation to the owner", async () => {
        const { fetch, rejected, forwardedTo } = await receive({
            from: "forwarding-noreply@google.com",
            headers: { from: "Gmail Team <forwarding-noreply@google.com>" },
        });

        expect(forwardedTo).toBe("owner@gmail.com");
        expect(rejected).toBeUndefined();
        expect(fetch).not.toHaveBeenCalled();
    });

    it.each<[string, Mail]>([
        ["mail nobody forwarded", { from: "someone@spam.example", headers: { subject: "hello" } }],
        [
            "other mail from Google, such as a stranger's Drive share",
            {
                from: "drive-shares-dm-noreply@google.com",
                headers: {
                    from: '"Stranger (via Google Drive)" <drive-shares-dm-noreply@google.com>',
                },
            },
        ],
        [
            "mail with a second From header naming Gmail's forwarding sender",
            {
                from: "someone@spam.example",
                headers: [
                    ["from", "someone@spam.example"],
                    ["from", "forwarding-noreply@google.com"],
                ],
            },
        ],
    ])("rejects %s, without uploading it", async (_, mail) => {
        const { fetch, rejected, forwardedTo } = await receive(mail);

        expect(rejected).toMatch(/only takes mail forwarded by its owner/);
        expect(forwardedTo).toBeUndefined();
        expect(fetch).not.toHaveBeenCalled();
    });

    it.each<[string, Mail, RegExp]>([
        [
            "Finchie does not take it, so the owner knows",
            { fetch: () => Promise.resolve(new Response("", { status: 302 })) },
            /HTTP 302.*upload it by hand/,
        ],
        [
            "Finchie cannot be reached",
            { fetch: () => Promise.reject(new Error("connection refused")) },
            /could not reach Finchie/,
        ],
        [
            "something unexpected fails",
            {
                from: "forwarding-noreply@google.com",
                headers: { from: "forwarding-noreply@google.com" },
                forward: () => Promise.reject(new Error("destination not verified")),
            },
            /failed to handle this mail/,
        ],
        [
            "its settings are not in place yet",
            { env: { ...env, ACCESS_CLIENT_SECRET: undefined } },
            /not set up/,
        ],
    ])("bounces the mail when %s", async (_, mail, reason) => {
        expect((await receive(mail)).rejected).toMatch(reason);
    });
});
