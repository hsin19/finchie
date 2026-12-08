import { ESLint } from "eslint";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import {
    expect,
    it,
} from "vitest";

const web = fileURLToPath(new URL("../..", import.meta.url));
const files = ["src/lint/amounts.ts", "src/lint/Amounts.svelte"];

it("refuses every string turned into a number outside #lib/money.js and #lib/numbers.js, and nothing else", async () => {
    // The project's own configuration, which leaves these files out of `pnpm lint`.
    const eslint = new ESLint({ cwd: web, ignore: false });
    for (const file of files) {
        const [result] = await eslint.lintFiles([file]);
        const reported = result.messages.filter(m => m.ruleId === "finchie/no-number-from-string").map(m => m.line);
        const lines = readFileSync(new URL(`../../${file}`, import.meta.url), "utf8").split("\n");
        // A line ends in "// refused", or, in markup, follows "<!-- refused: the next line -->".
        const marked = lines.flatMap((line, i) => line.endsWith("// refused") || lines[i - 1]?.trim() === "<!-- refused: the next line -->" ? [i + 1] : []);
        expect(marked.length).toBeGreaterThan(0);
        expect({ file, reported }).toEqual({ file, reported: marked });
        expect(result.messages.filter(m => m.ruleId !== "finchie/no-number-from-string")).toEqual([]);
    }
}, 60_000);
