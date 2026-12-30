<script lang="ts">
    import type { MonthBill } from "#lib/bills.js";
    import { niceStep } from "#lib/chart.js";
    import ChartPanel from "#lib/components/ChartPanel.svelte";
    import Columns from "#lib/components/Columns.svelte";
    import type { Month } from "#lib/dates.js";
    import { institution, sortInstitutions } from "#lib/institutions.js";
    import { approx, formatAmount } from "#lib/money.js";
    import { statementsHref } from "#lib/urls.js";

    let {
        bills,
        partial,
    }: {
        /** Oldest first. */
        bills: MonthBill[];
        /** A month some banks have not closed yet: drawn fainter. */
        partial?: Month;
    } = $props();

    // About four round steps (1, 2, or 5 × 10ⁿ) up to the tallest column as drawn: a bank's credit
    // balance lowers the month's total but not its stack.
    const ticks = $derived.by(() => {
        const max = Math.max(0, ...bills.map((b) => stack(b).total));
        if (max <= 0) return [0];
        const step = niceStep(max, 4);
        return Array.from({ length: Math.ceil(max / step) + 1 }, (_, i) => i * step);
    });
    const top = $derived(ticks.at(-1) || 1);

    const banks = $derived(
        sortInstitutions([...new Set(bills.flatMap((b) => b.parts.map((p) => p.institution)))]),
    );

    // A credit balance has nothing to stack; its amount still shows in the tooltip and the table.
    function stack(bill: MonthBill) {
        const parts = bill.parts.filter((p) => approx(p.amount) > 0);
        return { parts, total: parts.reduce((n, p) => n + approx(p.amount), 0) };
    }

    function describe(bill: MonthBill): string {
        const parts = bill.parts
            .map((p) => `${institution(p.institution).name} ${formatAmount(p.amount)}`)
            .join("、");
        return `${bill.month} 帳單 ${formatAmount(bill.total)}${parts ? `：${parts}` : ""}`;
    }
</script>

{#snippet bank(id: string)}
    <span>
        <span
            class="mr-1.5 inline-block size-2 rounded-[2px]"
            style:background={institution(id).color}
        ></span
        >{institution(id).name}
    </span>
{/snippet}

<ChartPanel
    title="TREND · 每月帳單"
    items={bills}
    key={(b) => b.month}
    columns={["MONTH", ...banks.map((b) => institution(b).name), "TOTAL"]}
>
    {#snippet chart()}
        <Columns
            items={bills}
            key={(b) => b.month}
            label={(b) => b.month.slice(5)}
            accent={(b) => b.month === partial}
            height="h-[200px]"
            gutter={36}
            {ticks}
            at={(tick) => (tick / top) * 100}
            tipClass="min-w-40"
        >
            {#snippet column(bill, hover)}
                {const { parts, total } = $derived(stack(bill))}
                <a
                    href={statementsHref(bill.month)}
                    aria-label={describe(bill)}
                    class="flex h-full flex-1 flex-col justify-end rounded-t-[4px] hover:bg-raised focus-visible:bg-raised"
                    {...hover}
                >
                    <span
                        class="mx-auto flex w-[60%] max-w-6 flex-col-reverse {bill.month === partial
                            ? 'opacity-55'
                            : ''}"
                        style:height="{Math.min(100, (total / top) * 100)}%"
                    >
                        {#each parts as part, j (part.institution)}
                            <span
                                class="block {j > 0 ? 'border-b-2 border-panel' : ''} {j ===
                                parts.length - 1
                                    ? 'rounded-t-[4px]'
                                    : ''}"
                                style:height="{(approx(part.amount) / total) * 100}%"
                                style:background={institution(part.institution).color}
                            ></span>
                        {/each}
                    </span>
                </a>
            {/snippet}
            {#snippet tip(bill)}
                <div class="mb-1 flex justify-between gap-4">
                    <span class="text-ink-bright">{bill.month}</span><span class="text-ink-bright">
                        {formatAmount(bill.total)}
                    </span>
                </div>
                {#each bill.parts as part (part.institution)}
                    <div class="flex items-center justify-between gap-4 text-dim">
                        {@render bank(part.institution)}
                        <span class="tabular-nums">{formatAmount(part.amount)}</span>
                    </div>
                {:else}
                    <div class="text-mute">沒有帳單</div>
                {/each}
                {#if bill.month === partial}<div class="mt-1 text-mute">還有銀行沒出帳</div>{/if}
            {/snippet}
        </Columns>

        {#if banks.length > 0}
            <div class="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-dim">
                {#each banks as id (id)}{@render bank(id)}{/each}
            </div>
        {/if}
    {/snippet}
    {#snippet row(bill)}
        <td class="py-1.5 pr-2"><a href={statementsHref(bill.month)}>{bill.month}</a></td>
        {#each banks as id (id)}
            {const part = $derived(bill.parts.find((p) => p.institution === id))}
            <td class="px-2 py-1.5 text-right {part ? 'text-dim' : 'text-mute'}">
                {part ? formatAmount(part.amount) : "—"}
            </td>
        {/each}
        <td class="py-1.5 pl-2 text-right">{formatAmount(bill.total)}</td>
    {/snippet}
</ChartPanel>
