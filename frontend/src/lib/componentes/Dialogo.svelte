<script lang="ts">
  import type { Snippet } from 'svelte';
  let { abierto = $bindable(false), titulo, children, alCerrar, ancho }: { abierto?: boolean; titulo: string; children: Snippet; alCerrar?: () => void; ancho?: string } = $props();
  let d = $state<HTMLDialogElement>();
  const id = $props.id();
  $effect(() => {
    if (!d) return;
    if (abierto && !d.open) d.showModal();
    if (!abierto && d.open) d.close();
  });
</script>

<dialog bind:this={d} aria-labelledby={id} style:width={ancho ? `min(${ancho}, calc(100vw - 2rem))` : undefined}
  onclose={() => { abierto = false; alCerrar?.(); }}
  onclick={(e) => { if (e.target === d) { const r = d.getBoundingClientRect(); if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) d.close(); } }}>
  {#if abierto}
    <h2 {id}>{titulo}</h2>
    {@render children()}
  {/if}
</dialog>

<style>
  h2 { margin-bottom: 0.9rem; font-size: 1.45rem; font-weight: 400; }
</style>
