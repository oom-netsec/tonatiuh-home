<script lang="ts">
  // El color nunca va solo: forma distinta por estado y su texto (visible u oculto para lector de pantalla).
  import { STATE } from '#lib/format';
  import { pulse } from '#lib/motion/choreography';
  let { e, text = true, t = 12 }: { e: 'ok' | 'warning' | 'down' | 'unknown'; text?: boolean; t?: number } = $props();
  let svg = $state<SVGElement>(), before: string | null = null;
  $effect(() => { if (before !== null && before !== e) pulse(svg); before = e; });
</script>

<span class="state {e}">
  <svg bind:this={svg} width={t} height={t} viewBox="0 0 12 12" aria-hidden="true">
    {#if e === 'ok'}<circle cx="6" cy="6" r="4" />
    {:else if e === 'warning'}<path d="M6 .8 11.6 11H.4z" />
    {:else if e === 'down'}<path d="M6 0 12 6 6 12 0 6z" /><path class="cut" d="M4 4l4 4M8 4 4 8" />
    {:else}<circle class="hollow" cx="6" cy="6" r="4" />{/if}
  </svg>
  <span class={text ? '' : 'viewer-only'}>{STATE[e]}</span>
</span>

<style>
  .state { display: inline-flex; align-items: center; gap: 0.5em; white-space: nowrap; }
  svg { flex: none; fill: currentColor; }
  .ok { color: var(--ok); } .warning { color: var(--aviso); } .down { color: var(--caido); } .unknown { color: var(--t3); }
  .hollow { fill: none; stroke: currentColor; stroke-width: 1.5; }
  .cut { stroke: var(--fondo); stroke-width: 1.4; fill: none; }
</style>
