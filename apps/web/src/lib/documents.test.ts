import { describe, expect, it } from "vite-plus/test";
import type { Document } from "#lib/api/client.js";
import {
    documentFilters,
    documentQuery,
    documentsById,
    finishedOutside,
    liveByState,
    openUrl,
    outcome,
    pendingKey,
    readDocumentFilters,
    replaceDocuments,
    shownCount,
    uploadRow,
    uploadSummary,
} from "./documents";
import { statement } from "./test/fixtures.js";

const doc = (status: Document["status"], more: Partial<Document> = {}): Document => ({
    id: 9,
    filename: "a.eml",
    contentType: "message/rfc822",
    sizeBytes: 1,
    sha256: "",
    receivedAt: "2026-11-09T00:00:00+08:00",
    status,
    warnings: [],
    lineCount: 0,
    accountCount: 0,
    deletable: false,
    ...more,
});

describe("openUrl", () => {
    const opens = (contentType: string, statuses: Document["status"][], url: string) => {
        expect(statuses.map((status) => openUrl({ id: 7, contentType, status }))).toEqual(
            statuses.map(() => url),
        );
    };

    it("opens a PDF decrypted, whatever became of parsing it", () => {
        opens("application/pdf", ["parsed", "failed", "pending"], "/api/documents/7/preview/pdf");
    });

    it("opens the statement PDF of an e-mail a parser recognized, and any other e-mail on its own page", () => {
        opens(
            "message/rfc822",
            ["parsed", "needs_review", "duplicate"],
            "/api/documents/7/preview/pdf",
        );
        opens("message/rfc822", ["failed", "skipped", "pending"], "/documents/7");
    });

    it("downloads anything else as uploaded", () => {
        opens("image/png", ["failed"], "/api/documents/7/content");
    });
});

describe("the document list", () => {
    it("reads its filters from the URL, ignoring one it does not know, and asks for the states a filter shows", () => {
        expect(readDocumentFilters(new URLSearchParams("show=todo&q=%20台新%20"))).toEqual({
            show: documentFilters[0],
            q: "台新",
        });
        expect(readDocumentFilters(new URLSearchParams("show=nope"))).toEqual({
            show: undefined,
            q: "",
        });
        // The next page continues after a document.
        expect(documentQuery({ show: documentFilters[0], q: "" }, 42)).toEqual({
            limit: 50,
            state: ["failed", "needs_review"],
            query: undefined,
            before: 42,
        });
        expect(documentQuery({ q: "" })).toEqual({
            limit: 50,
            state: undefined,
            query: undefined,
            before: undefined,
        });
        expect(documentQuery({ q: "台新" }).query).toBe("台新");
    });

    it("counts what a filter shows: to do is the failed and those that need review", () => {
        const byState = [
            { state: "parsed", count: 5 },
            { state: "needs_review", count: 2 },
            { state: "failed", count: 3 },
            { state: "skipped", count: 4 },
        ] as const;
        expect([shownCount([...byState], documentFilters[0]), shownCount([...byState])]).toEqual([
            5, 14,
        ]);
    });

    it("moves a document's count to its new state when a re-parse finishes", () => {
        expect(
            liveByState(
                [
                    { state: "parsed", count: 5 },
                    { state: "failed", count: 1 },
                ],
                [doc("failed")],
                new Map([[9, doc("parsed")]]),
            ),
        ).toEqual([{ state: "parsed", count: 6 }]);
    });
});

describe("outcome", () => {
    it("names the document a duplicate repeats and links to it", () => {
        expect(outcome(doc("duplicate", { duplicateOf: 335 })).link).toEqual({
            href: "/documents/335",
            text: "#335",
        });
        expect(outcome(doc("duplicate")).link).toBeUndefined();
    });

    it("tells a failure to fix from a file no parser handles, by what the backend says has to change", () => {
        expect(
            outcome(doc("failed", { failure: "layout", error: "layout changed" })),
        ).toMatchObject({
            text: "layout changed",
            tone: "neg",
            hint: expect.stringContaining("重新解析") as unknown,
        });
        expect(
            outcome(doc("skipped", { failure: "unsupported", error: "no parser claims it" })),
        ).toMatchObject({ tone: "dim", hint: expect.stringContaining("沒有 parser") as unknown });
        expect(outcome(doc("failed", { failure: "unavailable" })).hint).toContain("自己再試");
    });

    it("names each check of a bill that does not add up", () => {
        const checks = [
            {
                name: "本期新增款項",
                unit: "TWD",
                stated: "1200",
                computed: "1080",
                balanced: false,
            },
            { name: "繳款小計", unit: "TWD", stated: "-500", computed: "-500", balanced: true },
        ];
        expect(
            outcome(doc("needs_review"), statement({ id: 5, balanced: false, checks })),
        ).toMatchObject({
            text: "明細加總跟帳單對不上：本期新增款項 Δ +120",
            tone: "neg",
            link: { href: "/statements/5" },
        });
    });
});

describe("the layout's documents", () => {
    const of = (id: number, status: Document["status"]) => doc(status, { id });

    it("compares pending documents by their ids, in any order", () => {
        expect(pendingKey([of(12, "pending"), of(3, "pending")])).toBe(
            pendingKey([of(3, "pending"), of(12, "pending")]),
        );
        expect(pendingKey([])).toBe("");
    });

    it("has the newest and every pending one, the pending state winning", () => {
        const byId = documentsById(
            [of(40, "parsed"), of(39, "failed")],
            [of(39, "pending"), of(2, "pending")],
        );
        expect([...byId.keys()].sort((a, b) => a - b)).toEqual([2, 39, 40]);
        expect(byId.get(39)?.status).toBe("pending");
    });

    it("asks again for one it followed while pending and no longer has, and puts it in its place in the list", () => {
        const live = new Map([
            [40, of(40, "parsed")],
            [3, of(3, "pending")],
        ]);
        expect(finishedOutside([3, 2, 40], live)).toEqual([2]);
        expect(finishedOutside([], live)).toEqual([]);
        expect(
            replaceDocuments(
                [of(9, "parsed"), of(2, "failed"), of(1, "parsed")],
                [of(2, "parsed")],
            ).map((d) => [d.id, d.status]),
        ).toEqual([
            [9, "parsed"],
            [2, "parsed"],
            [1, "parsed"],
        ]);
    });
});

describe("uploads", () => {
    const upload = { key: 0, name: "a.eml", size: 10, sent: 0.42 };
    const sent = (status: Document["status"]) => doc(status, { id: 7, lineCount: 3 });

    it("goes from sending to what parsing gave", () => {
        expect(uploadRow(upload)).toMatchObject({
            tag: "uploading",
            stage: "uploading 42%",
            percent: 42,
        });
        expect(uploadRow({ ...upload, sent: 1, documentId: 7 }, sent("pending"))).toMatchObject({
            tag: "pending",
            percent: 80,
        });
        expect(uploadRow({ ...upload, sent: 1, documentId: 7 }, sent("parsed"))).toMatchObject({
            tag: "parsed",
            detail: "3 筆 · balanced",
            percent: 100,
        });
        expect(uploadRow({ ...upload, error: "not an e-mail" })).toMatchObject({
            tag: "failed",
            detail: "not an e-mail",
            tone: "neg",
        });
    });

    it("says when the same bytes came before", () => {
        expect(uploadRow({ ...upload, documentId: 7, same: true }, sent("parsed"))).toMatchObject({
            tag: "same",
            detail: "上傳過了，沿用 #7 · 3 筆 · balanced",
            tone: "dim",
        });
    });

    it("counts how they went", () => {
        expect(
            uploadSummary([
                { tag: "parsed" },
                { tag: "pending" },
                { tag: "uploading" },
                { tag: "needs_review" },
                { tag: "same" },
            ]),
        ).toEqual({ done: 1, running: 2, failed: 1, other: 1 });
    });
});
