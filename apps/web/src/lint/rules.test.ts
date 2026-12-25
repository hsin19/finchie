import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { ESLint } from "eslint";
import { expect, it } from "vite-plus/test";

// The project's own configuration, which leaves these files out of `pnpm lint`.
const eslint = new ESLint({ cwd: fileURLToPath(new URL("../..", import.meta.url)), ignore: false });

it.each([
    [
        "refuses an annotated load and every export SvelteKit does not take from a route's module, and nothing else",
        "no-restricted-syntax",
        ["src/lint/+page.ts", "src/lint/+layout.ts", "src/lint/cast/+page.ts"],
    ],
    [
        "refuses every string turned into a number outside #lib/money.js and #lib/numbers.js, and nothing else",
        "finchie/no-number-from-string",
        ["src/lint/amounts.ts", "src/lint/Amounts.svelte"],
    ],
    [
        "refuses reading a load's URL in what it defers, and nothing else",
        "finchie/load-reads-url-first",
        ["src/lint/deferred/+page.ts", "src/lint/event/+page.ts"],
    ],
    [
        "refuses a load the ledger does not reload, and a write outside change(), and nothing else",
        "no-restricted-imports",
        ["src/lint/untracked/+page.ts", "src/lint/writes.ts"],
    ],
    [
        "refuses a request outside api(), and nothing else",
        "no-restricted-globals",
        ["src/lint/requests.ts"],
    ],
    [
        "refuses a date in the browser's time zone and an exported snapshot, and nothing else",
        "no-restricted-syntax",
        ["src/lint/dates.ts", "src/lint/Snapshot.svelte"],
    ],
])(
    "%s",
    async (_, rule, files) => {
        for (const file of files) {
            const [result] = await eslint.lintFiles([file]);
            const lines = readFileSync(new URL(`../../${file}`, import.meta.url), "utf8").split(
                "\n",
            );
            // A line ends in "// refused", or, in markup, follows "<!-- refused: the next line -->".
            const marked = lines.flatMap((line, i) =>
                line.endsWith("// refused") ||
                lines[i - 1]?.trim() === "<!-- refused: the next line -->"
                    ? [i + 1]
                    : [],
            );
            expect(marked.length).toBeGreaterThan(0);
            expect({
                file,
                reported: result!.messages.map((m) => `${m.line} ${m.ruleId}`),
            }).toEqual({ file, reported: marked.map((line) => `${line} ${rule}`) });
        }
    },
    60_000,
);
