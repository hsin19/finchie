<script lang="ts">
    import type { Account, InvestmentPoint } from "#lib/api/client.js";
    import ChartPanel from "#lib/components/ChartPanel.svelte";
    import Tip from "#lib/components/Tip.svelte";
    import { investmentLines, investmentX } from "#lib/investments.js";
    import { formatAmount, roundWhole } from "#lib/money.js";
    import { behindNote } from "#lib/networth.js";
    import { signTone } from "#lib/tone.js";

    /**
     * What securities and exchange accounts are worth against what went into them, by day, as two lines or
     * as a table: all of them, or one of a kind on its page. What went into an exchange is every deposit and
     * withdrawal it reported; into a securities account, its worth on its first day here, then its trades'
     * money. A day before every account had reported is an estimate, and names those still to report.
     */
    let {
        points,
        kind,
        accounts = [],
    }: {
        points: InvestmentPoint[];
        /** One account's, of this kind; all of them when absent. */
        kind?: "securities" | "exchange";
        /** To name the accounts behind a point; not needed for one account's. */
        accounts?: readonly Account[];
    } = $props();

    let active = $state<number>();
    const lines = $derived(investmentLines(points));
    // Read only where there is a day to show: without one, ChartPanel shows `empty` in place of what needs these.
    const { first, last } = $derived.by(() => {
        const first = points[0];
        const last = points.at(-1);
        if (!first || !last) throw new Error("expected at least one day of investments to show");
        return { first, last };
    });

    const percent = (p: InvestmentPoint) =>
        p.returnPercent === undefined ? "—" : `${formatAmount(p.returnPercent, { signed: true })}%`;
</script>

{#snippet figure(label: string, value: string, tone?: string)}
    <div>
        <div class="label">{label}</div>
        <div class={tone}>{value}</div>
    </div>
{/snippet}

{#snippet tipLine(label: string, value: string, tone = "text-dim")}
    <div class="flex justify-between gap-4 {tone}">
        <span>{label}</span><span class="tabular-nums">{value}</span>
    </div>
{/snippet}

<ChartPanel
    title="INVEST · 投資"
    items={points}
    key={(p) => p.on}
    columns={["DAY", "WORTH", "IN", "GAIN"]}
    empty="證券和交易所還沒有市值，有了之後從那天開始算。"
    switchable={points.length > 0}
    scroll="max-h-80 overflow-auto"
>
    {#snippet top()}
        <div class="flex flex-wrap items-baseline gap-x-8 gap-y-2">
            {@render figure(
                "WORTH · 市值",
                `≈ NT$${formatAmount(roundWhole(last.worth))}`,
                "text-[20px] font-bold text-ink-bright",
            )}
            {@render figure("IN · 淨投入", `NT$${formatAmount(roundWhole(last.invested))}`)}
            {@render figure(
                "GAIN · 損益",
                formatAmount(roundWhole(last.gain), { signed: true }),
                signTone(last.gain),
            )}
            {@render figure("RETURN · 報酬率", percent(last), signTone(last.gain))}
        </div>
    {/snippet}
    {#snippet chart()}
        <div class="relative">
            {#if active !== undefined}
                <span
                    class="absolute inset-y-0 w-px bg-line-strong"
                    style:left="{investmentX(active, points.length)}%"
                ></span>
            {/if}
            <svg
                viewBox="0 0 100 100"
                preserveAspectRatio="none"
                class="relative block h-[160px] w-full overflow-visible"
                role="img"
                aria-label="市值與淨投入，{first.on} 到 {last.on}"
            >
                <polyline
                    points={lines.invested}
                    fill="none"
                    class="stroke-dim"
                    stroke-width="1.5"
                    stroke-dasharray="4 3"
                    vector-effect="non-scaling-stroke"
                />
                <polyline
                    points={lines.worth}
                    fill="none"
                    class="stroke-accent"
                    stroke-width="2"
                    vector-effect="non-scaling-stroke"
                />
            </svg>
            <div class="absolute inset-0 flex">
                {#each points as point, i (point.on)}
                    <div
                        role="presentation"
                        class="h-full flex-1"
                        onmouseenter={() => (active = i)}
                        onmouseleave={() => (active = undefined)}
                    ></div>
                {/each}
            </div>
            {#if active !== undefined}
                {const point = $derived(points[active])}
                {#if point}
                    <Tip
                        left="{investmentX(active, points.length)}%"
                        right={active < points.length / 2}
                        gap={8}
                        class="min-w-44 max-w-64"
                    >
                        <div class="mb-1 text-ink-bright">{point.on}</div>
                        {@render tipLine("市值", formatAmount(point.worth))}
                        {@render tipLine("淨投入", formatAmount(point.invested))}
                        {@render tipLine(
                            "損益",
                            formatAmount(point.gain, { signed: true }),
                            signTone(point.gain),
                        )}
                        {@render tipLine("報酬率", percent(point), signTone(point.gain))}
                        {#if point.unvalued > 0}
                            <div class="text-mute">{point.unvalued} 個帳戶沒有價格，兩邊都不計</div>
                        {/if}
                        {#if point.unpriced > 0}
                            <div class="text-mute">{point.unpriced} 筆轉入轉出沒有價格，不計</div>
                        {/if}
                        {#if !point.complete}
                            <div class="mt-1 text-accent">
                                {kind
                                    ? "估計：這個帳戶還沒回報到這天"
                                    : behindNote(point.behind, accounts)}
                            </div>
                        {/if}
                    </Tip>
                {/if}
            {/if}
        </div>
        <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 text-[12px] text-mute">
            <span>
                <span class="mr-1.5 inline-block h-0.5 w-3 bg-accent align-middle"></span>市值
                <span
                    class="mr-1.5 ml-3 inline-block w-3 border-t-2 border-dashed border-dim align-middle"
                ></span
                >淨投入
            </span>
            <span class="tabular-nums">{first.on} – {last.on}</span>
        </div>
    {/snippet}
    {#snippet row(point)}
        <td class="py-1.5 pr-2">{point.on}{point.complete ? "" : " · 估計"}</td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(point.worth)}</td>
        <td class="px-2 py-1.5 text-right text-dim">{formatAmount(point.invested)}</td>
        <td class="py-1.5 pl-2 text-right {signTone(point.gain)}">
            {formatAmount(point.gain, { signed: true })} · {percent(point)}
        </td>
    {/snippet}
    {#snippet bottom()}
        <!-- What went into a brokerage before Finchie saw it is unknown, so its first day's worth counts as put in. -->
        <div class="text-[12px] text-mute">
            {#if kind === "exchange"}
                算進讀到的每一筆入金、出金、充幣、提幣（第一次讀時回溯兩年）；Finchie
                開始有價格之前的外幣和幣，用最早的價格估。
            {:else if kind === "securities"}
                從
                {first.on}
                起算：那天的市值當作本金，之後加減買賣成交。現金股利進交割戶，看不到，不計。
            {:else}
                交易所算進讀到的每一筆出入金（第一次讀時回溯兩年），Finchie
                開始有價格之前的外幣和幣用最早的價格估；證券從第一天有收盤價起，把那天的市值當作本金，之後加減買賣成交，現金股利看不到，不計。
            {/if}
        </div>
    {/snippet}
</ChartPanel>
