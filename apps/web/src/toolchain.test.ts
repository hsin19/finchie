import { readFileSync } from "node:fs";
import vitePlus from "vite-plus/package.json";
import { expect, it } from "vite-plus/test";

it("has the vite and vitest versions this Vite+ release is tied to in the pnpm catalog", () => {
    const workspace = readFileSync(new URL("../pnpm-workspace.yaml", import.meta.url), "utf8");
    const catalog = (name: string) => new RegExp(`^  '?${name}'?: (.+)$`, "m").exec(workspace)?.[1];
    const { vite, vitest } = vitePlus.dependencies;

    expect(
        {
            vite: catalog("vite"),
            vitest: catalog("vitest"),
            "@vitest/coverage-v8": catalog("@vitest/coverage-v8"),
        },
        "Vite+ is released with one version of each, and says nothing when it runs on another. Do not bump these one by one: when " +
            "vite-plus moves, set the versions expected here in pnpm-workspace.yaml and run `pnpm install`. Do not use `vp migrate` for " +
            "it: it can replace ESLint with Oxlint, which cannot read a component's template.",
    ).toEqual({ vite, vitest, "@vitest/coverage-v8": vitest });
});
