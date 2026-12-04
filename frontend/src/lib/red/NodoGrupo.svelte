<script lang="ts">
  import { NodeResizer, type NodeProps } from '@xyflow/svelte';
  let { data, selected, width, height }: NodeProps = $props();
  const d = $derived(data as { titulo: string; color: string; edita: boolean; alMedir: () => void });
</script>

{#if d.edita}<NodeResizer isVisible={selected} minWidth={240} minHeight={130} onResizeEnd={() => d.alMedir()} />{/if}
<div class="grupo" class:sel={selected} style:width="{width}px" style:height="{height}px" style:--c={d.color}><span>{d.titulo}</span></div>

<style>
  .grupo { border: 1px solid var(--filo-fuerte); border-top: 1px solid var(--c); background: rgb(255 244 207 / 0.016); }
  .grupo span { display: block; padding: 0.7rem 1rem; font: 400 18px var(--titulos); color: var(--t2); }
  .sel { border-color: var(--metal); }
</style>
