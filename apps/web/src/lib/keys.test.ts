// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vite-plus/test";
import { claims, listen } from "./keys";

/** Dispatches a keydown on `target` and reports whether a shortcut listener on window would take it. */
function press(
    target: EventTarget,
    key: string,
    init: KeyboardEventInit = {},
): boolean | undefined {
    let claimed: boolean | undefined;
    const listener = (event: KeyboardEvent) => (claimed = claims(event));
    window.addEventListener("keydown", listener);
    target.dispatchEvent(
        new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init }),
    );
    window.removeEventListener("keydown", listener);
    return claimed;
}

function add<K extends keyof HTMLElementTagNameMap>(
    tag: K,
    setup: (el: HTMLElementTagNameMap[K]) => void = () => {},
) {
    const el = document.createElement(tag);
    setup(el);
    document.body.append(el);
    return el;
}

afterEach(() => document.body.replaceChildren());

describe("claims", () => {
    it("takes plain keys on the page, but none with a modifier", () => {
        expect([press(document.body, "j"), press(document.body, "Enter")]).toEqual([true, true]);
        expect([
            press(document.body, "k", { metaKey: true }),
            press(document.body, "t", { ctrlKey: true }),
        ]).toEqual([false, false]);
    });

    it("leaves Enter and Space on a focused control to the browser, but not letters", () => {
        const button = add("button");
        expect([
            press(button, "Enter"),
            press(button, " "),
            press(
                add("a", (a) => (a.href = "/statements")),
                "Enter",
            ),
            press(button, "j"),
        ]).toEqual([false, false, false, true]);
    });

    it("never takes keys while typing", () => {
        const typing: [HTMLElement, string][] = [
            [add("input"), "j"],
            [add("input", (i) => (i.type = "search")), "j"],
            [add("input", (i) => (i.type = "number")), "n"],
            [add("textarea"), "Escape"],
            [add("select"), "t"],
        ];
        expect(typing.map(([field, key]) => press(field, key))).toEqual([
            false,
            false,
            false,
            false,
            false,
        ]);
    });

    it("keeps working on a focused checkbox, but leaves it Space and Enter", () => {
        const checkbox = add("input", (i) => (i.type = "checkbox"));
        expect(["j", "/", " ", "Enter"].map((key) => press(checkbox, key))).toEqual([
            true,
            true,
            false,
            false,
        ]);
    });

    it("leaves keys that belong to an IME composition alone", () => {
        expect(press(document.body, "Enter", { isComposing: true })).toBe(false);
        // Safari: the Enter that confirms a candidate comes after compositionend, as keyCode 229.
        // eslint-disable-next-line @typescript-eslint/no-deprecated -- what composing() has to go by there
        const code = (keyCode: number): KeyboardEventInit => ({ keyCode });
        expect(press(document.body, "Enter", code(229))).toBe(false);
        expect(press(document.body, "j", code(74))).toBe(true);
    });

    it("leaves every key to an open dialog, Esc included", () => {
        const dialog = add("dialog", (d) => d.setAttribute("open", ""));
        const close = document.createElement("button");
        dialog.append(close);
        expect(press(close, "s")).toBe(false);
        expect(press(document.body, "Escape")).toBe(false);
        dialog.removeAttribute("open");
        expect(press(document.body, "s")).toBe(true);
    });
});

describe("listen", () => {
    /** Who takes "/" of the layout, which listens first, and a page listening for `key`. */
    function slash(key: string, active?: () => boolean): string[] {
        const calls: string[] = [];
        const stopLayout = listen(window, { "/": () => calls.push("layout") }, { global: true });
        const stopPage = listen(window, { [key]: () => calls.push("page") }, { active });
        document.body.dispatchEvent(
            new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true }),
        );
        stopPage();
        stopLayout();
        return calls;
    }

    it("gives a page the key before the layout, even when the layout listened first", () => {
        expect(slash("/")).toEqual(["page"]);
    });

    it("lets the layout have the page's keys while the page rests, and keys the page does not use", () => {
        expect(slash("/", () => false)).toEqual(["layout"]);
        expect(slash("j")).toEqual(["layout"]);
    });
});
