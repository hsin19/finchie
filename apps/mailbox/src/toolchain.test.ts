import vitePlus from "vite-plus/package.json";
import { expect, it } from "vite-plus/test";
import workspace from "../pnpm-workspace.yaml?raw";

it("has the vite and vitest versions this Vite+ release is tied to in the pnpm catalog", () => {
    const catalog = (name: string) => new RegExp(`^  '?${name}'?: (.+)$`, "m").exec(workspace)?.[1];
    const { vite, vitest } = vitePlus.dependencies;

    expect(
        {
            vite: catalog("vite"),
            vitest: catalog("vitest"),
            "@vitest/coverage-v8": catalog("@vitest/coverage-v8"),
        },
        "Vite+ is released with one version of each, and says nothing when it runs on another. Do not bump these one by one in " +
            "pnpm-workspace.yaml: upgrade them together with `pnpm dlx --package=vite-plus@latest vp migrate --no-interactive`.",
    ).toEqual({ vite, vitest, "@vitest/coverage-v8": vitest });
});
