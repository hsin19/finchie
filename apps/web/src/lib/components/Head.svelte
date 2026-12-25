<script lang="ts">
    import type { Snippet } from "svelte";

    /**
     * A table's header row: `columns` left-aligned but for those whose index is in `right`. `lead`, a column
     * of its own, goes first.
     */
    let {
        columns,
        right = [],
        y = "py-2",
        first = "pr-2",
        last = "pl-2",
        lead,
    }: {
        columns: string[];
        right?: number[];
        y?: string;
        first?: string;
        last?: string;
        lead?: Snippet;
    } = $props();
</script>

<thead>
    <tr class="text-left text-mute">
        {@render lead?.()}
        {#each columns as column, i (i)}
            <th
                class="{y} font-medium {i === 0 && !lead
                    ? first
                    : i === columns.length - 1
                      ? last
                      : 'px-2'} {right.includes(i) ? 'text-right' : ''}"
            >
                {column}
            </th>
        {/each}
    </tr>
</thead>
