<script lang="ts">
    import Loaded from "#lib/components/Loaded.svelte";
    import type { PageProps } from "./$types";
    import Content from "./Content.svelte";

    let { data }: PageProps = $props();
</script>

<Loaded {data} {Content} route="/statements/[id]" />
