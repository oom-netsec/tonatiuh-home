<script lang="ts">
  // El color nunca va solo: forma distinta por estado y su texto (visible u oculto para lector de pantalla).
  import { ESTADO } from '#lib/formato';
  import { pulso } from '#lib/movimiento/coreografia';
  let { e, texto = true, t = 12 }: { e: 'ok' | 'aviso' | 'caido' | 'desconocido'; texto?: boolean; t?: number } = $props();
  let svg = $state<SVGElement>(), antes: string | null = null;
  $effect(() => { if (antes !== null && antes !== e) pulso(svg); antes = e; });
</script>

<span class="estado {e}">
  <svg bind:this={svg} width={t} height={t} viewBox="0 0 12 12" aria-hidden="true">
    {#if e === 'ok'}<circle cx="6" cy="6" r="4" />
    {:else if e === 'aviso'}<path d="M6 .8 11.6 11H.4z" />
    {:else if e === 'caido'}<path d="M6 0 12 6 6 12 0 6z" /><path class="corte" d="M4 4l4 4M8 4 4 8" />
    {:else}<circle class="hueca" cx="6" cy="6" r="4" />{/if}
  </svg>
  <span class={texto ? '' : 'solo-lector'}>{ESTADO[e]}</span>
</span>

<style>
  .estado { display: inline-flex; align-items: center; gap: 0.5em; white-space: nowrap; }
  svg { flex: none; fill: currentColor; }
  .ok { color: var(--ok); } .aviso { color: var(--aviso); } .caido { color: var(--caido); } .desconocido { color: var(--t3); }
  .hueca { fill: none; stroke: currentColor; stroke-width: 1.5; }
  .corte { stroke: var(--fondo); stroke-width: 1.4; fill: none; }
</style>
