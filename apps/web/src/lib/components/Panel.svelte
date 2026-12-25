<script lang="ts">
    import type { Snippet } from "svelte";

    /** A panel of rows under its heading (`h1` for the page's own), with a note beside it: `note`, or `aside`. */
    let {
        title,
        note,
        aside,
        h1 = false,
        children,
    }: {
        title: string;
        note?: string;
        aside?: Snippet;
        h1?: boolean;
        children: Snippet;
    } = $props();
</script>

<section class="panel px-3.5 pt-1 pb-2.5">
    <div class="flex flex-wrap items-baseline justify-between gap-2 py-2.5">
        <svelte:element this={h1 ? "h1" : "h2"} class="label">{title}</svelte:element>
        <span class="text-[12px] text-mute">
            {#if aside}{@render aside()}{:else}{note}{/if}
        </span>
    </div>
    {@render children()}
</section>
