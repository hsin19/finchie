<!-- What finchie/no-number-from-string refuses in a component (amounts.test.ts): each line marked as refused is reported, and no other. -->
<script lang="ts">
import type { components } from "#lib/api/schema.js";
import { approx } from "#lib/money.js";

let { rows }: { rows: components["schemas"]["Transaction"][]; } = $props();
const total = $derived(rows.reduce((sum, t) => sum + parseFloat(t.amount), 0)); // refused
const share = $derived(approx(rows[0].amount));
</script>

<p>{total} {share}</p>
<!-- refused: the next line -->
<p>{Number(rows[0].amount) * 2}</p>
<!-- refused: the next line -->
{#each rows as t (t.id)}<span>{+t.amount}</span>{/each}
