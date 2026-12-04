<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { BaseEdge, EdgeLabel, getSmoothStepPath, type EdgeProps } from '@xyflow/svelte';
  import { trazo, type P } from './rutas';
  let { id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, selected, data }: EdgeProps = $props();
  const d = $derived(data as { tipo: string; mbps: number | null; puerto: string | null; nuevo: boolean; puntos: P[] | null });
  // Mientras se arrastra una punta, la ruta calculada ya no le llega (los conectores miden 9 px): se dibuja la escuadra simple hasta soltar.
  const sirve = $derived.by(() => { const p = d.puntos; if (!p) return false; const a = p[0]!, b = p[p.length - 1]!; return Math.hypot(a[0] - sourceX, a[1] - sourceY) < 14 && Math.hypot(b[0] - targetX, b[1] - targetY) < 14; });
  const c = $derived.by(() => { if (sirve) return trazo(d.puntos!); const s = getSmoothStepPath({ sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, borderRadius: 4 }); return { d: s[0], medio: [s[1], s[2]] as P }; });
</script>

<BaseEdge {id} path={c.d} class="cable {d.tipo} {selected ? 'elegido' : ''} {d.nuevo ? 'nuevo' : ''}" interactionWidth={22} />
{#if selected}<EdgeLabel x={c.medio[0]} y={c.medio[1]}><span class="rot">{[d.puerto, d.mbps ? `${d.mbps} Mb/s` : null, d.tipo === 'wifi' ? di('red.wiFi') : d.tipo].filter(Boolean).join(' · ')}</span></EdgeLabel>{/if}

<style>
  .rot { padding: 0.2rem 0.6rem; background: var(--fondo-2); border: 1px solid var(--metal); font-size: 12px; color: var(--t1); white-space: nowrap; }
</style>
