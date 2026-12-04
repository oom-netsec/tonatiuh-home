<script lang="ts">
  import { valor } from '#lib/idioma/valores';
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  let { clave, horas, nombre }: { clave: string; horas: number; nombre: string } = $props();
  const r = untrack(() => { const c = clave, h = horas; return usar(`metrica:${c}:${h}`, () => pedir(api.GET('/operacion/metricas/{clave}', { params: { path: { clave: c }, query: { horas: h } } }))); });
  const vs = $derived(r.datos?.puntos.flatMap((p) => (p.v === null ? [] : [p.v])) ?? []);
</script>

<Cargar {r} forma="grafica">
  {#snippet children(s)}
    <dl><div><dt>{di('operacion.ultimo')}</dt><dd><Numero v={vs.at(-1)} d={1} u={valor(s.unidad)} metal /></dd></div><div><dt>{di('operacion.minimo')}</dt><dd><Numero v={vs.length ? Math.min(...vs) : null} d={1} u={valor(s.unidad)} /></dd></div><div><dt>{di('operacion.maximo')}</dt><dd><Numero v={vs.length ? Math.max(...vs) : null} d={1} u={valor(s.unidad)} /></dd></div></dl>
    <Grafica series={[{ nombre, serie: s }]} alto={17} />
    {#if s.porHora}<p class="tenue">{di('operacion.promedioHoraFranjaVa')}</p>{/if}
  {/snippet}
</Cargar>

<style>dl { display: flex; align-items: flex-end; flex-wrap: wrap; gap: 1rem 3rem; margin: 0 0 1rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.6rem; line-height: 1.2; } div:first-child dd { font-size: 3rem; font-weight: 300; line-height: 1.1; }</style>
