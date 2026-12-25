import { expect, it } from "vite-plus/test";
import { readLine, readStatementsView, statementHref, statementsHref } from "./urls";

const read = (href: string) => new URL(href, "https://finchie.test").searchParams;

it("reads the statements page's URL back as the view it links to", () => {
    expect(readStatementsView(read(statementsHref("2026-10")))).toEqual({
        all: false,
        month: "2026-10",
    });
    expect(readStatementsView(read(statementsHref("all")))).toEqual({ all: true });
    expect(readStatementsView(read(statementsHref()))).toEqual({ all: false, month: undefined });
    expect(readStatementsView(read("/statements?m=2026-13"))).toEqual({
        all: false,
        month: undefined,
    });
});

it("links a statement's line, and reads only a line id back", () => {
    expect([statementHref(5, 812), statementHref(5)]).toEqual([
        "/statements/5?line=812",
        "/statements/5",
    ]);
    expect(
        ["/statements/5?line=812", "/statements/5?line=x", "/statements/5"].map((href) =>
            readLine(read(href)),
        ),
    ).toEqual([812, undefined, undefined]);
});
