<script lang="ts">
    import type { MonthFlow } from "#lib/cashflow.js";
    import { niceStep } from "#lib/chart.js";
    import ChartPanel from "#lib/components/ChartPanel.svelte";
    import Columns from "#lib/components/Columns.svelte";
    import { transactionsHref } from "#lib/filters.js";
    import { approx, formatAmount, sign } from "#lib/money.js";

    let {
        flows,
        year,
        others,
    }: {
        /** Oldest first. */
        flows: MonthFlow[];
        /** This year's months so far, added up. */
        year: { name: string; received: string; spent: string; net: string; months: number };
        /** Units other than the base one, over the months: not drawn, only named. */
        others: { unit: string; received: string; spent: string }[];
    } = $props();

    // What came in rises from the zero line and what went out hangs below it, on one scale: about three
    // round steps (1, 2, or 5 × 10ⁿ) on the longer side.
    const scale = $derived.by(() => {
        const up = Math.max(0, ...flows.map((f) => approx(f.received)));
        const down = Math.max(0, ...flows.map((f) => -approx(f.spent)));
        const longest = Math.max(up, down);
        if (longest <= 0) return { ticks: [0], top: 1, bottom: 0 };
        const step = niceStep(longest, 3);
        const top = Math.ceil(up / step) * step;
        const bottom = Math.ceil(down / step) * step;
        const ticks = Array.from(
            { length: (top + bottom) / step + 1 },
            (_, i) => i * step - bottom,
        );
        return { ticks, top, bottom };
    });
    const span = $derived(scale.top + scale.bottom || 1);
    /** Percent of the plot, from its bottom. */
    const at = (value: number) => ((value + scale.bottom) / span) * 100;
    const zero = $derived(at(0));

    function describe(f: MonthFlow): string {
        return `${f.month} 收入 ${formatAmount(f.received)}、支出 ${formatAmount(f.spent)}、結餘 ${formatAmount(f.net, { signed: true })}${f.complete ? "" : "（還沒到齊）"}`;
    }

    const month = (f: MonthFlow) => transactionsHref({ period: f.month, hideTransfers: true });
</script>

{#snippet swatch(color: string)}
    <span class="mr-1.5 inline-block size-2 rounded-[2px] {color}"></span>
{/snippet}

<ChartPanel
    title="CASHFLOW · 一年收支"
    items={flows}
    key={(f) => f.month}
    columns={["MONTH", "收入", "支出", "結餘"]}
    gap="gap-x-4 gap-y-2"
>
    {#snippet top()}
        <!-- The year so far: what the owner most wants of it. -->
        <dl class="m-0 flex flex-wrap gap-x-8 gap-y-2">
            <div>
                <dt class="label">{year.name} 年結餘</dt>
                <dd
                    class="m-0 text-[20px] font-bold {sign(year.net) < 0
                        ? 'text-neg'
                        : 'text-ink-bright'}"
                >
                    {formatAmount(year.net, { signed: true })}
                </dd>
            </div>
            <div>
                <dt class="label">收入</dt>
                <dd class="m-0">{formatAmount(year.received)}</dd>
            </div>
            <div>
                <dt class="label">支出</dt>
                <dd class="m-0">{formatAmount(year.spent)}</dd>
            </div>
            <div class="self-end text-[12px] text-mute">{year.months} 個月</div>
        </dl>
    {/snippet}
    {#snippet chart()}
        <Columns
            items={flows}
            key={(f) => f.month}
            label={(f) => f.month.slice(5)}
            accent={(f) => !f.complete}
            height="h-[200px]"
            gutter={40}
            ticks={scale.ticks}
            {at}
            tipClass="min-w-44"
        >
            {#snippet column(flow, hover)}
                <a
                    href={month(flow)}
                    aria-label={describe(flow)}
                    class="relative h-full flex-1 rounded-[4px] hover:bg-raised focus-visible:bg-raised"
                    {...hover}
                >
                    <span
                        class="absolute inset-x-0 top-0 bottom-0 mx-auto w-[60%] max-w-6 {flow.complete
                            ? ''
                            : 'opacity-50'}"
                    >
                        <!-- In from the zero line up, out from it down; a hairline of the panel keeps them apart. -->
                        <span
                            class="absolute inset-x-0 rounded-t-[4px] bg-pos"
                            style:bottom="calc({zero}% + 1px)"
                            style:height="{(approx(flow.received) / span) * 100}%"
                        ></span>
                        <span
                            class="absolute inset-x-0 rounded-b-[4px] bg-neg"
                            style:top="calc({100 - zero}% + 1px)"
                            style:height="{(-approx(flow.spent) / span) * 100}%"
                        ></span>
                        <!-- What was left: the month's net. -->
                        <span
                            class="absolute -inset-x-1 h-[2px] rounded-full bg-ink-bright"
                            style:bottom="calc({at(approx(flow.net))}% - 1px)"
                        ></span>
                    </span>
                </a>
            {/snippet}
            {#snippet tip(flow)}
                <div class="mb-1 text-ink-bright">{flow.month}</div>
                <div class="flex justify-between gap-4 text-dim">
                    <span>{@render swatch("bg-pos")}收入</span><span class="tabular-nums">
                        {formatAmount(flow.received)}
                    </span>
                </div>
                <div class="flex justify-between gap-4 text-dim">
                    <span>{@render swatch("bg-neg")}支出</span><span class="tabular-nums">
                        {formatAmount(flow.spent)}
                    </span>
                </div>
                <div class="flex justify-between gap-4 text-ink">
                    <span>
                        <span
                            class="mr-1.5 inline-block h-[2px] w-2 bg-ink-bright align-middle"
                        ></span
                        >結餘
                    </span><span class="tabular-nums">
                        {formatAmount(flow.net, { signed: true })}
                    </span>
                </div>
                {#if !flow.complete}<div class="mt-1 text-mute">帳單或對帳單還沒到齊</div>{/if}
            {/snippet}
        </Columns>

        <div class="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-dim">
            <span>{@render swatch("bg-pos")}收入</span>
            <span>{@render swatch("bg-neg")}支出</span>
            <span>
                <span class="mr-1.5 inline-block h-[2px] w-2.5 bg-ink-bright align-middle"></span
                >結餘
            </span>
            <span class="text-mute">
                <span class="text-accent">淡色</span>：帳單或對帳單還沒到齊
            </span>
        </div>
    {/snippet}
    {#snippet row(flow)}
        <td class="py-1.5 pr-2">
            <a href={month(flow)}>{flow.month}</a>
            {#if !flow.complete}<span class="text-mute">（未到齊）</span>{/if}
        </td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(flow.received)}</td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(flow.spent)}</td>
        <td class="py-1.5 pl-2 text-right {sign(flow.net) < 0 ? 'text-neg' : 'text-pos'}">
            {formatAmount(flow.net, { signed: true })}
        </td>
    {/snippet}
    {#snippet bottom()}
        <p class="m-0 text-[12px] text-mute">
            所有帳戶的進出：不算自己帳戶之間的轉帳、繳卡費、轉進交易所的錢、證券買賣與點數。{#each
                others as other (other.unit)
            }
                另有 {other.unit} 收入 {formatAmount(other.received)}、支出
                {formatAmount(other.spent)}。
            {/each}
        </p>
    {/snippet}
</ChartPanel>
