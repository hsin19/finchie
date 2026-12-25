<!-- What finchie/no-number-from-string refuses in a component (rules.test.ts): each line marked as refused is reported, and no other. -->
<script lang="ts">
    import type { components } from "#lib/api/schema.js";
    import { approx } from "#lib/money.js";

    type Transaction = components["schemas"]["Transaction"];

    let { rows, row }: { rows: Transaction[]; row: Transaction } = $props();
    const total = $derived(rows.reduce((sum, t) => sum + parseFloat(t.amount), 0)); // refused
    const share = $derived(approx(row.amount));
</script>

<p>{total} {share}</p>
<!-- refused: the next line -->
<p>{Number(row.amount) * 2}</p>
<!-- refused: the next line -->
<p>{-row.amount}</p>
<!-- refused: the next line -->
{#each rows as t (t.id)}<span>{+t.amount}</span>{/each}
