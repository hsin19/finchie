import { ESLint } from "eslint";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import {
    expect,
    it,
} from "vitest";

const web = fileURLToPath(new URL("../..", import.meta.url));
const files = ["src/lint/+page.ts", "src/lint/+layout.ts", "src/lint/cast/+page.ts"];

it("refuses an annotated load and every export SvelteKit does not take from a route's module, and nothing else", async () => {
    // The project's own configuration, which leaves these files out of `pnpm lint`.
    const eslint = new ESLint({ cwd: web, ignore: false });
    for (const file of files) {
        const [result] = await eslint.lintFiles([file]);
        const lines = readFileSync(new URL(`../../${file}`, import.meta.url), "utf8").split("\n");
        const marked = lines.flatMap((line, i) => (line.endsWith("// refused") ? [i + 1] : []));
        expect(marked.length).toBeGreaterThan(0);
        expect({ file, reported: result.messages.map(m => `${m.line} ${m.ruleId}`) }).toEqual({ file, reported: marked.map(line => `${line} no-restricted-syntax`) });
    }
}, 60_000);
