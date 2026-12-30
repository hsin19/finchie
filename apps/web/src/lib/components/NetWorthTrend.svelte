<script lang="ts">
    import type { Account, NetWorthPoint } from "#lib/api/client.js";
    import ChartPanel from "#lib/components/ChartPanel.svelte";
    import Columns from "#lib/components/Columns.svelte";
    import { formatAmount } from "#lib/money.js";
    import { behindNote, trendColumns } from "#lib/networth.js";

    /**
     * Net worth at each month end and today (ADR 0023), as columns around zero, or as a table. A point
     * before every account had reported is an estimate: drawn fainter, and said so.
     */
    let { points, accounts = [] }: { points: NetWorthPoint[]; accounts?: readonly Account[] } =
        $props();

    const trend = $derived(trendColumns(points));
</script>

<ChartPanel
    title="TREND · 淨額"
    items={points}
    key={(p) => p.on}
    columns={["DAY", "ASSETS", "LIABILITIES", "NET"]}
    empty="還沒有可以算的日子。"
>
    {#snippet chart()}
        <!-- "10" for a month end, "11/11" for a day within a month (today). -->
        <Columns
            items={trend.columns}
            key={(c) => c.point.on}
            label={({ point }, i) =>
                i === points.length - 1 ? point.on.slice(5).replace("-", "/") : point.on.slice(5, 7)
            }
            accent={(c) => !c.point.complete}
            height="h-[160px]"
            zero={trend.zero}
            tipClass="min-w-44 max-w-64"
        >
            {#snippet column(column, hover)}
                {const point = $derived(column.point)}
                <div
                    role="img"
                    aria-label="{point.on} 淨額 {formatAmount(point.net)}{point.complete
                        ? ''
                        : '（估計）'}"
                    class="relative h-full flex-1 rounded-t-[4px] hover:bg-raised"
                    {...hover}
                >
                    <span
                        class="absolute left-1/2 w-[60%] max-w-6 -translate-x-1/2 rounded-[2px] {column.negative
                            ? 'bg-neg'
                            : 'bg-accent'} {point.complete ? '' : 'opacity-40'}"
                        style:bottom="{column.bottom}%"
                        style:height="{Math.max(column.height, 0.5)}%"
                    ></span>
                </div>
            {/snippet}
            {#snippet tip({ point })}
                <div class="mb-1 flex justify-between gap-4">
                    <span class="text-ink-bright">{point.on}</span><span class="text-ink-bright">
                        {formatAmount(point.net)}
                    </span>
                </div>
                <div class="flex justify-between gap-4 text-dim">
                    <span>資產</span><span class="tabular-nums">{formatAmount(point.assets)}</span>
                </div>
                <div class="flex justify-between gap-4 text-dim">
                    <span>負債</span><span class="tabular-nums">
                        {formatAmount(point.liabilities)}
                    </span>
                </div>
                {#if point.unvalued > 0}
                    <div class="text-mute">{point.unvalued} 個帳戶沒有價格，不計</div>
                {/if}
                {#if !point.complete}
                    <div class="mt-1 text-accent">
                        {behindNote(point.behind, accounts)}
                    </div>
                {/if}
            {/snippet}
        </Columns>
        <div class="text-[12px] text-mute">淡色的是估計：那天之後還有帳戶沒回報（ADR 0023）</div>
    {/snippet}
    {#snippet row(point)}
        <td class="py-1.5 pr-2">{point.on}{point.complete ? "" : " · 估計"}</td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(point.assets)}</td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(point.liabilities)}</td>
        <td class="py-1.5 pl-2 text-right {point.complete ? '' : 'text-mute'}">
            {formatAmount(point.net)}
        </td>
    {/snippet}
</ChartPanel>
