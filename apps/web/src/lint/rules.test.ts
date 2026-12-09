import { ESLint } from "eslint";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import {
    expect,
    it,
} from "vitest";

// The project's own configuration, which leaves these files out of `pnpm lint`.
const eslint = new ESLint({ cwd: fileURLToPath(new URL("../..", import.meta.url)), ignore: false });

it.each([
    ["refuses an annotated load and every export SvelteKit does not take from a route's module, and nothing else", "no-restricted-syntax", ["src/lint/+page.ts", "src/lint/+layout.ts", "src/lint/cast/+page.ts"]],
    ["refuses every string turned into a number outside #lib/money.js and #lib/numbers.js, and nothing else", "finchie/no-number-from-string", ["src/lint/amounts.ts", "src/lint/Amounts.svelte"]],
])("%s", async (_, rule, files) => {
    for (const file of files) {
        const [result] = await eslint.lintFiles([file]);
        const lines = readFileSync(new URL(`../../${file}`, import.meta.url), "utf8").split("\n");
        // A line ends in "// refused", or, in markup, follows "<!-- refused: the next line -->".
        const marked = lines.flatMap((line, i) => line.endsWith("// refused") || lines[i - 1]?.trim() === "<!-- refused: the next line -->" ? [i + 1] : []);
        expect(marked.length).toBeGreaterThan(0);
        expect({ file, reported: result.messages.map(m => `${m.line} ${m.ruleId}`) }).toEqual({ file, reported: marked.map(line => `${line} ${rule}`) });
    }
}, 60_000);
