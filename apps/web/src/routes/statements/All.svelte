<script lang="ts">
    import { resolve } from "$app/paths";
    import ArrowRight from "@lucide/svelte/icons/arrow-right";
    import CalendarDays from "@lucide/svelte/icons/calendar-days";
    import type { Document, Statement } from "#lib/api/client.js";
    import Head from "#lib/components/Head.svelte";
    import Key from "#lib/components/Key.svelte";
    import Panel from "#lib/components/Panel.svelte";
    import Tag from "#lib/components/Tag.svelte";
    import { monthOf } from "#lib/dates.js";
    import { institution } from "#lib/institutions.js";
    import { formatAmount } from "#lib/money.js";
    import { checksText, statementStatus } from "#lib/statements.js";
    import { statementsHref } from "#lib/urls.js";

    // Documents, those that produced no statement among them, are on /documents.
    let {
        statements,
        documents,
    }: { statements: Statement[]; documents: ReadonlyMap<number, Document> } = $props();
</script>

<!-- The layout's statements: the newest ones, a window of the API's largest page. -->
<Panel title="STATEMENTS · 全部帳單（{statements.length}）" h1>
    {#snippet aside()}依結帳日，新的在上 · <a
            href={statementsHref()}
            class="text-dim hover:text-ink"
        >
            <Key hint="l" icon={CalendarDays} /> 按月看 <ArrowRight />
        </a>{/snippet}
    <div class="overflow-x-auto">
        <table class="w-full min-w-[680px] border-collapse">
            <Head
                columns={[
                    "STATUS",
                    "BANK",
                    "CLOSING",
                    "DUE",
                    "PAID",
                    "TOTAL_DUE",
                    "ROWS",
                    "RECONCILE",
                ]}
                right={[5, 6]}
            />
            <tbody>
                {#each statements as s (s.id)}
                    <tr class="border-t border-rule hover:bg-raised">
                        <td class="py-2.5 pr-2">
                            <Tag status={statementStatus(s, documents.get(s.documentId))} />
                        </td>
                        <td class="px-2 py-2.5">
                            <a href={resolve("/statements/[id]", { id: String(s.id) })}>
                                {institution(s.institution).name}
                                {monthOf(s.closingDate)}
                            </a>
                        </td>
                        <td class="px-2 py-2.5 text-dim">{s.closingDate}</td>
                        <td class="px-2 py-2.5 text-dim">{s.dueDate}</td>
                        <td
                            class="px-2 py-2.5 {s.paidOn ? 'text-pos' : 'text-mute'}"
                            title={s.paidOn ? "" : "還沒看到繳款：等涵蓋到期日的存款對帳單"}
                        >
                            {s.paidOn ?? "—"}
                        </td>
                        <td class="px-2 py-2.5 text-right">
                            {formatAmount(s.totalDue)} <span class="text-mute">{s.currency}</span>
                        </td>
                        <td class="px-2 py-2.5 text-right text-dim">{s.transactionCount}</td>
                        <td class="py-2.5 pl-2 {s.balanced ? 'text-pos' : 'text-neg'}">
                            {checksText(s)}
                        </td>
                    </tr>
                {:else}
                    <tr class="border-t border-rule">
                        <td colspan="8" class="py-3 text-mute">
                            還沒有帳單。<a href={resolve("/documents")}>上傳 <ArrowRight /></a>
                        </td>
                    </tr>
                {/each}
            </tbody>
        </table>
    </div>
</Panel>
