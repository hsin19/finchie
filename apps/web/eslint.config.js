import js from "@eslint/js";
import svelte from "eslint-plugin-svelte";
import {
    defineConfig,
    globalIgnores,
} from "eslint/config";
import globals from "globals";
import ts from "typescript-eslint";
import { noNumberFromString } from "./eslint.rules.js";

// What SvelteKit takes from a route's +page.ts or +layout.ts: its own names, and private ones starting with `_`.
const routeExport = "/^(load|ssr|csr|prerender|trailingSlash|config|entries|_.*)$/";
const notRouteExport = "SvelteKit takes only its own exports from +page.ts and +layout.ts (load, ssr, csr, prerender, trailingSlash, config, entries) and names starting with `_`, and refuses any other only at run time, in dev. Move a shared constant or function to src/lib/, or start a private one's name with `_`.";

export default defineConfig(
    // src/lint/ breaks the web app's own rules on purpose, for their tests.
    globalIgnores(["build/", ".svelte-kit/", "node_modules/", "src/lib/api/schema.d.ts", "src/lint/"]),
    js.configs.recommended,
    ts.configs.recommended,
    svelte.configs.recommended,
    {
        languageOptions: { globals: { ...globals.browser, ...globals.node } },
        rules: {
            // TypeScript already reports undefined names, and knows about ambient types.
            "no-undef": "off",
        },
    },
    {
        files: ["src/**/*.ts", "src/**/*.svelte"],
        languageOptions: {
            parserOptions: {
                projectService: true,
                tsconfigRootDir: import.meta.dirname,
                parser: ts.parser,
                extraFileExtensions: [".svelte"],
            },
        },
        // Only the promise rules from the type-checked set: the `no-unsafe-*` rules fire on the
        // `any`s svelte2tsx emits for template bindings.
        rules: {
            "@typescript-eslint/await-thenable": "error",
            "@typescript-eslint/no-floating-promises": "error",
            "@typescript-eslint/no-misused-promises": "error",
            "finchie/no-number-from-string": "error",
        },
        plugins: { finchie: { rules: { "no-number-from-string": noNumberFromString } } },
    },
    {
        files: ["src/**/*.ts", "src/**/*.svelte"],
        rules: {
            "no-restricted-imports": ["error", {
                paths: [{
                    name: "@lucide/svelte",
                    message: 'The package root passes every check but makes svelte-check and Vite compile all of Lucide\'s icons. Import each icon from its own path: import Check from "@lucide/svelte/icons/check".',
                }],
            }],
        },
    },
    {
        files: ["src/**/+page.ts", "src/**/+layout.ts"],
        rules: {
            "no-restricted-syntax": [
                "error",
                {
                    selector: "ExportNamedDeclaration > VariableDeclaration > VariableDeclarator[id.name='load']:matches([id.typeAnnotation], :has(> TSAsExpression.init))",
                    message: "`load: PageLoad` or `as PageLoad` gives the load PageLoad's return type, so the page's `data` loses its own. Write `export const load = (async (...) => { ... }) satisfies PageLoad;` (LayoutLoad in a layout).",
                },
                {
                    selector: `:matches(ExportNamedDeclaration > VariableDeclaration > VariableDeclarator, ExportNamedDeclaration > FunctionDeclaration, ExportNamedDeclaration > ClassDeclaration, ExportNamedDeclaration > TSEnumDeclaration):not([id.name=${routeExport}])`,
                    message: notRouteExport,
                },
                {
                    selector: "ExportDefaultDeclaration, ExportAllDeclaration[exportKind='value']",
                    message: notRouteExport,
                },
                {
                    selector: `ExportNamedDeclaration[exportKind='value'] > ExportSpecifier[exportKind='value']:not([exported.name=${routeExport}])`,
                    message: notRouteExport,
                },
            ],
        },
    },
);
