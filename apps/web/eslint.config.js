import js from "@eslint/js";
import svelte from "eslint-plugin-svelte";
import {
    defineConfig,
    globalIgnores,
} from "eslint/config";
import globals from "globals";
import ts from "typescript-eslint";
import {
    loadReadsUrlFirst,
    noNumberFromString,
} from "./eslint.rules.js";

// What SvelteKit takes from a route's +page.ts or +layout.ts: its own names, and private ones starting with `_`.
const routeExport = "/^(load|ssr|csr|prerender|trailingSlash|config|entries|_.*)$/";
const notRouteExport = "SvelteKit takes only its own exports from +page.ts and +layout.ts (load, ssr, csr, prerender, trailingSlash, config, entries) and names starting with `_`, and refuses any other only at run time, in dev. Move a shared constant or function to src/lib/, or start a private one's name with `_`.";

// A rule named again for some files replaces its options there, so what several blocks refuse is listed once here.

const lucideRoot = {
    name: "@lucide/svelte",
    message: 'The package root passes every check but makes svelte-check and Vite compile all of Lucide\'s icons. Import each icon from its own path: import Check from "@lucide/svelte/icons/check".',
};
const API_CLIENT = "(^#lib/api|^\\.)/client(\\.js)?$";
const writer = {
    regex: API_CLIENT,
    importNames: ["writer"],
    message: "A change to the ledger goes through change() (#lib/api/mutations.js), which hands its request the API's writing methods: change(api => api.POST(...)). It reports a failure the same way everywhere and reloads every page that reads the ledger.",
};
const untrackedApi = {
    regex: API_CLIENT,
    importNames: ["api"],
    message: "A load reads the API through ledgerApi({ fetch, depends }), which reruns the load when the ledger changes; through api() nothing would, and the page would go stale after a change. A page that must not reload with the ledger says why in an eslint-disable.",
};

const localDates = [
    {
        selector: "NewExpression[callee.name='Date'][arguments.length=0]",
        message: "The owner's day is Taipei's, wherever the browser is (ADR 0004): today() and thisMonth() from #lib/dates.js, not a Date in the browser's time zone, which is another day for part of each day.",
    },
    {
        selector: "CallExpression[callee.property.name=/^(getFullYear|getMonth|getDate|getDay|toLocaleDateString)$/]",
        message: "This reads a date in the browser's time zone. The ledger's dates are calendar dates without one, and the owner's day is Taipei's (ADR 0004): use #lib/dates.js, or add what is missing there.",
    },
];

export default defineConfig(
    // src/lint/ breaks the web app's own rules on purpose, for their tests.
    globalIgnores(["build/", ".svelte-kit/", "node_modules/", "src/lib/api/schema.d.ts", "src/lint/"]),
    js.configs.recommended,
    ts.configs.recommended,
    svelte.configs.recommended,
    {
        // A disable that no longer disables anything goes: it would hide the next mistake on its line.
        linterOptions: { reportUnusedDisableDirectives: "error" },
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
            "no-restricted-imports": ["error", { paths: [lucideRoot], patterns: [writer] }],
        },
        plugins: { finchie: { rules: { "load-reads-url-first": loadReadsUrlFirst, "no-number-from-string": noNumberFromString } } },
    },
    {
        files: ["src/**/*.ts", "src/**/*.svelte"],
        ignores: ["src/lib/dates.ts", "src/**/*.test.ts"],
        rules: { "no-restricted-syntax": ["error", ...localDates] },
    },
    {
        files: ["src/**/*.ts", "src/**/*.svelte"],
        ignores: ["src/lib/api/*.ts"],
        rules: {
            "no-restricted-globals": [
                "error",
                ...["fetch", "XMLHttpRequest"].map(name => ({
                    name,
                    message: "Requests go through api() (#lib/api/client.js): it types them by the contract and notices when Cloudflare Access has ended the session (session.ts), which here would look like a network error. One it cannot make, such as an upload that reports its progress, belongs in src/lib/api/.",
                })),
            ],
        },
    },
    {
        files: ["src/lib/api/mutations.ts", "src/lib/push.ts", "src/lib/api/client.test.ts"],
        rules: { "no-restricted-imports": ["error", { paths: [lucideRoot] }] },
    },
    {
        files: ["src/**/*.svelte"],
        rules: {
            "no-restricted-syntax": ["error", ...localDates, {
                selector: "ExportNamedDeclaration > VariableDeclaration > VariableDeclarator[id.name='snapshot'], ExportSpecifier[exported.name='snapshot']",
                message: "An exported snapshot silently does nothing here: SvelteKit reads it from the route's own component as it restores, and the content is another component, drawn later on the app's first page (Loaded.svelte). Call snapshot({ id, capture, restore }) from $app/navigation, as documents/Content.svelte does.",
            }],
        },
    },
    {
        files: ["src/**/+page.ts", "src/**/+layout.ts"],
        rules: {
            "finchie/load-reads-url-first": "error",
            "no-restricted-imports": ["error", { paths: [lucideRoot], patterns: [writer, untrackedApi] }],
            "no-restricted-syntax": [
                "error",
                ...localDates,
                {
                    selector: "ExportNamedDeclaration > VariableDeclaration > VariableDeclarator[id.name='load']:matches([id.typeAnnotation], :has(> TSAsExpression.init))",
                    message: "`load: PageLoad` or `as PageLoad` gives the load PageLoad's return type, so the page's `data` loses its own. Write `export const load = (async (...) => { ... }) satisfies PageLoad;` (LayoutLoad in a layout).",
                },
                {
                    selector: [
                        `:matches(ExportNamedDeclaration > VariableDeclaration > VariableDeclarator, ExportNamedDeclaration > FunctionDeclaration, ExportNamedDeclaration > ClassDeclaration, ExportNamedDeclaration > TSEnumDeclaration):not([id.name=${routeExport}])`,
                        "ExportDefaultDeclaration, ExportAllDeclaration[exportKind='value']",
                        `ExportNamedDeclaration[exportKind='value'] > ExportSpecifier[exportKind='value']:not([exported.name=${routeExport}])`,
                    ].join(", "),
                    message: notRouteExport,
                },
            ],
        },
    },
);
