<script lang="ts">
  import type { Snippet } from 'svelte';
  let { open = $bindable(false), title, children, onClose, width }: { open?: boolean; title: string; children: Snippet; onClose?: () => void; width?: string } = $props();
  let d = $state<HTMLDialogElement>();
  const id = $props.id();
  $effect(() => {
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  });
</script>

<dialog bind:this={d} aria-labelledby={id} style:width={width ? `min(${width}, calc(100vw - 2rem))` : undefined}
  onclose={() => { open = false; onClose?.(); }}
  onclick={(e) => { if (e.target === d) { const r = d.getBoundingClientRect(); if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) d.close(); } }}>
  {#if open}
    <h2 {id}>{title}</h2>
    {@render children()}
  {/if}
</dialog>

<style>
  h2 { margin-bottom: 0.9rem; font-size: 1.45rem; font-weight: 400; }
</style>
