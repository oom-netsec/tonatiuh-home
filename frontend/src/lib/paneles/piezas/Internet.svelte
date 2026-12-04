<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { usarResumen } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { tasa } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  const r = usarResumen(), n = $derived(vivo.internet ?? r.datos?.internet), b = $derived(tasa(n?.consumoBajadaBps));
</script>

<Cargar {r} forma="cifras" filas={1}>{#snippet children()}{#if n}
  <p class:t-caido={n.enLinea === false}><Icono n={n.enLinea ? 'ok' : n.enLinea === false ? 'caido' : 'desconocido'} t={18} /> {n.enLinea ? di('paneles.conInternet') : n.enLinea === false ? di('paneles.sinInternet') : di('comun.sinDato2')}</p>
  <dl><div><dt>{di('paneles.bajando')}</dt><dd><Numero v={b.v} d={b.d} u={b.u} metal /></dd></div><div><dt>{di('paneles.latencia')}</dt><dd><Numero v={n.latenciaMs} u="ms" /></dd></div></dl>
{/if}{/snippet}</Cargar>

<style>p { display: flex; align-items: center; gap: 0.5rem; margin: 0 0 0.5rem; } dl { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin: 0; } dt { font-size: 0.78rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.4rem; line-height: 1.15; }</style>
