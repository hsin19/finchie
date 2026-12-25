import {
    configDefaults,
    defineConfig,
} from "vite-plus";
import { lint } from "./vite.shared.ts";

export default defineConfig({
    test: {
        // Vitest's defaults (in Actions, with annotations on failed tests) and results for Codecov.
        reporters: [...configDefaults.reporters, "junit"],
        outputFile: { junit: "junit.xml" },
        coverage: {
            include: ["src/**/*.ts"],
            // Paths from the repository root: apps/web has a src/ of its own.
            reporter: ["text-summary", ["lcovonly", { projectRoot: "../.." }]],
        },
    },
    lint: { ...lint, ignorePatterns: [".wrangler", "coverage"] },
});
