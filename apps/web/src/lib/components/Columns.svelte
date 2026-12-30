<script lang="ts" generics="T">
    import type { Snippet } from "svelte";
    import { compact } from "#lib/chart.js";
    import Tip from "#lib/components/Tip.svelte";

    /**
     * A column chart: a `column` and a `label` under it for each item, over a scale of `ticks` written in a
     * `gutter` px wide (`at`: where a value is, in percent from the bottom), or over a zero line at `zero`
     * percent. Hovering or focusing a column (the handlers `column` is given) shows its `tip`.
     */
    let {
        items,
        key,
        label,
        accent,
        column,
        tip,
        tipClass,
        height,
        gutter = 0,
        ticks = [],
        at = () => 0,
        zero,
    }: {
        items: T[];
        key: (item: T) => string;
        label: (item: T, i: number) => string;
        /** A label drawn in the accent colour. */
        accent: (item: T) => boolean;
        column: Snippet<
            [T, Record<"onmouseenter" | "onmouseleave" | "onfocus" | "onblur", () => void>]
        >;
        tip: Snippet<[T]>;
        tipClass: string;
        height: string;
        gutter?: number;
        ticks?: number[];
        at?: (value: number) => number;
        zero?: number;
    } = $props();

    let active = $state<number>();
    const hover = (i: number) => ({
        onmouseenter: () => (active = i),
        onmouseleave: () => (active = undefined),
        onfocus: () => (active = i),
        onblur: () => (active = undefined),
    });
</script>

<div class="relative">
    <div class="relative {height}">
        {#each ticks as tick (tick)}
            {const bottom = $derived(`${at(tick)}%`)}
            <div
                class="absolute right-0 border-t {tick === 0
                    ? 'border-line-strong'
                    : 'border-rule'}"
                style:left="{gutter}px"
                style:bottom
            ></div>
            <span
                class="absolute left-0 translate-y-1/2 pr-1.5 text-right text-[10px] text-mute tabular-nums"
                style:width="{gutter}px"
                style:bottom
            >
                {compact(tick)}
            </span>
        {/each}
        {#if zero !== undefined}
            <div
                class="absolute inset-x-0 border-t border-line-strong"
                style:bottom="{zero}%"
            ></div>
        {/if}
        <div
            class="absolute inset-y-0 right-0 flex"
            style:left="{gutter}px"
            data-sveltekit-preload-data="tap"
        >
            {#each items as item, i (key(item))}{@render column(item, hover(i))}{/each}
        </div>
    </div>
    <div class="mt-1 flex text-[10px] text-mute tabular-nums" style:padding-left="{gutter}px">
        {#each items as item, i (key(item))}
            <span class="flex-1 text-center {accent(item) ? 'text-accent' : ''}">
                {label(item, i)}
            </span>
        {/each}
    </div>
    {#if active !== undefined}
        {const item = $derived(items[active])}
        {const right = $derived(active < items.length / 2)}
        {#if item !== undefined}
            <Tip
                left="{gutter}px + (100% - {gutter}px) * {(active + (right ? 1 : 0)) /
                items.length}"
                {right}
                gap={4}
                class={tipClass}
            >
                {@render tip(item)}
            </Tip>
        {/if}
    {/if}
</div>
