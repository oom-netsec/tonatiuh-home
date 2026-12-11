<script lang="ts">
  import { NodeResizer, type NodeProps } from '@xyflow/svelte';
  let { data, selected, width, height }: NodeProps = $props();
  const d = $derived(data as { title: string; color: string; edits: boolean; onMeasure: () => void });
</script>

{#if d.edits}<NodeResizer isVisible={selected} minWidth={240} minHeight={130} onResizeEnd={() => d.onMeasure()} />{/if}
<div class="group" class:sel={selected} style:width="{width}px" style:height="{height}px" style:--c={d.color}><span>{d.title}</span></div>

<style>
  .group { border: 1px solid var(--edge-strong); border-top: 1px solid var(--c); background: rgb(255 244 207 / 0.016); }
  .group span { display: block; padding: 0.7rem 1rem; font: 400 18px var(--headings); color: var(--t2); }
  .sel { border-color: var(--metal); }
</style>
