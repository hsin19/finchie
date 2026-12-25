<script lang="ts">
    import { goto } from "$app/navigation";
    import { documentsById } from "#lib/documents.js";
    import { onKeys } from "#lib/keys.svelte.js";
    import type { Shown } from "#lib/stream.svelte.js";
    import { statementsHref } from "#lib/urls.js";
    import type { PageData } from "./$types";
    import All from "./All.svelte";
    import Period from "./Period.svelte";

    let { data }: { data: Shown<PageData> } = $props();

    onKeys("statements", {
        l: () => void goto(statementsHref(data.view === "all" ? undefined : "all")),
    });
</script>

{#if data.view === "all"}
    <All statements={data.statements} documents={documentsById(data.documents, data.pending)} />
{:else}
    <Period {data} />
{/if}
