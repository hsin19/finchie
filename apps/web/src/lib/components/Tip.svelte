<script lang="ts">
    import type { Snippet } from "svelte";

    /**
     * A chart's tooltip beside what it is about, not over it: right of `left` (a CSS length) in the chart's
     * left half, left of it in the right half, `gap` px off.
     */
    let {
        left,
        right,
        gap,
        class: className,
        children,
    }: { left: string; right: boolean; gap: number; class: string; children: Snippet } = $props();
</script>

<div
    role="tooltip"
    class="pointer-events-none absolute top-0 z-10 {className} rounded-[6px] border border-line-strong bg-ground px-3 py-2 text-[12px] shadow-lg {right
        ? ''
        : '-translate-x-full'}"
    style:left="calc({left}
    {right ? '+' : '-'}
    {gap}px)"
>
    {@render children()}
</div>
