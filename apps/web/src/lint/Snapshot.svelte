<script lang="ts">
    // What no-restricted-syntax refuses in a component (rules.test.ts): an exported snapshot, and a local date.
    // Left out of `pnpm lint`.
    import { snapshot as keep } from "$app/navigation";

    let draft = $state("");
    keep<string>({ id: "draft", capture: () => draft, restore: (value) => (draft = value) });
    export const snapshot = { capture: () => draft, restore: (value: string) => (draft = value) }; // refused
</script>

<input bind:value={draft} />
<!-- refused: the next line -->
<p>{new Date().toISOString()}</p>
