<script lang="ts">
  // La pantalla de pared: su panel si le pusieron uno; si no, la de siempre. Sin asas ni botones.
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { Turnos } from '#lib/camaras/turnos.svelte';
  import { escena } from '#lib/estado/escena.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
  import Pared from '#lib/casa/Pared.svelte';
  import PiezaPanel from './PiezaPanel.svelte';
  import Rejilla from './Rejilla.svelte';
  import { nombrePieza } from './tipos';
  const r = usar('panel-pared', () => pedir(api.GET('/pared/panel')), 'panel'), turnos = new Turnos(2);
  const p = $derived(r.datos?.panel ?? null);
  $effect(() => { const e = p?.escena ?? null; untrack(() => { if (e) escena.poner(e); else escena.quitar(); }); return () => escena.quitar(); });
</script>

{#if p}<main class="pared-panel"><Rejilla piezas={p.piezas} nombre={nombrePieza}>{#snippet pieza(x)}<PiezaPanel p={x} {turnos} pared />{/snippet}</Rejilla></main>{:else if r.datos || r.error}<Pared />{/if}

<style>.pared-panel { min-height: 100dvh; padding: 1.2rem; } .pared-panel :global(.toca) { display: none; }</style>
