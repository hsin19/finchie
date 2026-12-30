<script lang="ts" generics="T">
    import type { Snippet } from "svelte";
    import Head from "#lib/components/Head.svelte";

    /**
     * A chart's panel: its title and a "chart · table" switch over `chart`, or a table of `items`, newest
     * first, a `row` each under `columns` (all but the first figures). `top` and `bottom` show in either view;
     * `empty`, when there are no items, in place of all three.
     */
    let {
        title,
        items,
        key,
        columns,
        row,
        chart,
        top,
        bottom,
        empty,
        switchable = true,
        gap = "gap-2",
        scroll = "overflow-x-auto",
    }: {
        title: string;
        /** Oldest first. */
        items: T[];
        key: (item: T) => string;
        columns: string[];
        row: Snippet<[T]>;
        chart: Snippet;
        top?: Snippet;
        bottom?: Snippet;
        empty?: string;
        switchable?: boolean;
        gap?: string;
        scroll?: string;
    } = $props();

    let view = $state<"chart" | "table">("chart");
    const views = ["chart", "table"] as const;
</script>

<section class="panel flex flex-col gap-3 p-3 md:p-3.5">
    <div class="flex flex-wrap items-baseline justify-between {gap}">
        <h2 class="label">{title}</h2>
        {#if switchable}
            <div role="group" aria-label="檢視方式" class="flex gap-1.5 text-[12px]">
                {#each views as option, i (option)}
                    {#if i > 0}<span class="text-mute">·</span>{/if}
                    <button
                        type="button"
                        aria-pressed={view === option}
                        class={
                            view === option
                                ? "text-accent underline underline-offset-4"
                                : "text-mute hover:text-ink"
                        }
                        onclick={() => (view = option)}
                    >
                        {option}
                    </button>
                {/each}
            </div>
        {/if}
    </div>
    {#if empty !== undefined && items.length === 0}
        <p class="m-0 text-mute">{empty}</p>
    {:else}
        {@render top?.()}
        {#if view === "chart"}
            {@render chart()}
        {:else}
            <div class={scroll}>
                <table class="w-full border-collapse text-[12px] tabular-nums">
                    <Head {columns} right={columns.map((_, i) => i).slice(1)} y="py-1.5" />
                    <tbody>
                        {#each items.toReversed() as item (key(item))}
                            <tr class="border-t border-rule">
                                {@render row(item)}
                            </tr>
                        {/each}
                    </tbody>
                </table>
            </div>
        {/if}
        {@render bottom?.()}
    {/if}
</section>
