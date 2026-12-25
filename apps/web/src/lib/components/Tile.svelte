<script lang="ts">
    import type { ResolvedPathname } from "$app/types";

    /** A figure in the row atop a page: what it is, the figure, and a line on it; a link with `href`. */
    let {
        label,
        title,
        value,
        tone,
        note,
        noteTone = "text-dim",
        href,
    }: {
        label: string;
        title?: string;
        value: string;
        tone: string;
        note: string;
        noteTone?: string;
        href?: ResolvedPathname;
    } = $props();
</script>

<svelte:element
    this={href ? "a" : "div"}
    {href}
    class={[
        "panel flex flex-col gap-1 p-3 md:p-3.5",
        href && "text-ink hover:border-line-strong hover:text-ink",
    ]}
>
    <span class="text-[10px] tracking-[0.12em] text-mute" {title}>{label}</span>
    <span class="text-[20px] font-bold md:text-[24px] {tone}">{value}</span>
    <span class="text-[11px] {noteTone}">{note}</span>
</svelte:element>
