<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { BaseEdge, EdgeLabel, getSmoothStepPath, type EdgeProps } from '@xyflow/svelte';
  import { stroke, type P } from './routes';
  let { id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, selected, data }: EdgeProps = $props();
  const d = $derived(data as { type: string; mbps: number | null; port: string | null; new: boolean; points: P[] | null });
  // Mientras se arrastra una punta, la ruta calculada ya no le llega (los conectores miden 9 px): se dibuja la escuadra simple hasta soltar.
  const webglWorks = $derived.by(() => { const p = d.points; if (!p) return false; const a = p[0]!, b = p[p.length - 1]!; return Math.hypot(a[0] - sourceX, a[1] - sourceY) < 14 && Math.hypot(b[0] - targetX, b[1] - targetY) < 14; });
  const c = $derived.by(() => { if (webglWorks) return stroke(d.points!); const s = getSmoothStepPath({ sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, borderRadius: 4 }); return { d: s[0], middle: [s[1], s[2]] as P }; });
</script>

<BaseEdge {id} path={c.d} class="cable {d.type} {selected ? 'chosen' : ''} {d.new ? 'new' : ''}" interactionWidth={22} />
{#if selected}<EdgeLabel x={c.middle[0]} y={c.middle[1]}><span class="rot">{[d.port, d.mbps ? `${d.mbps} Mb/s` : null, d.type === 'wifi' ? tr('network.wiFi') : d.type].filter(Boolean).join(' · ')}</span></EdgeLabel>{/if}

<style>
  .rot { padding: 0.2rem 0.6rem; background: var(--fondo-2); border: 1px solid var(--metal); font-size: 12px; color: var(--t1); white-space: nowrap; }
</style>
