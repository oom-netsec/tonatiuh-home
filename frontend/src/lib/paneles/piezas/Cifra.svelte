<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { valor } from '#lib/idioma/valores';
  import { hace } from '#lib/formato';
  import { metrica } from '#lib/operacion/nombres';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  let { clave, horas, grafica, alto }: { clave: string; horas: number; grafica: boolean; alto: number } = $props();
  const eq = usarEquipos();
  const r = untrack(() => { const c = clave, h = horas; return usar(`metrica:${c}:${h}`, () => pedir(api.GET('/operacion/metricas/{clave}', { params: { path: { clave: c }, query: { horas: h } } })), 'metricas'); });
  const nombre = $derived(metrica(clave, (id) => eq.datos?.find((e) => e.id === id)?.nombre));
  // Lo medido no trae evento propio: se vuelve a pedir con las lecturas, a lo más una vez por minuto (el tráfico llega cada 10 s); lo mismo no se vuelve a pintar.
  let ultima = Date.now();
  $effect(() => vivo.al('trafico', () => { if (Date.now() - ultima < 60_000) return; ultima = Date.now(); void r.cargar(); }));
</script>

<Cargar {r} forma={grafica ? 'grafica' : 'cifras'} filas={1}>
  {#snippet children(s)}{@const u = s.puntos.filter((p) => p.v !== null).at(-1)}
    {#if grafica}<Grafica series={[{ nombre, serie: s }]} alto={Math.max(5, alto * 9 - 8)} />
    {:else}<p class="n">{#if u}<Numero v={u.v} d={1} u={valor(s.unidad)} metal />{:else}{di('paneles.sinDato')}{/if}</p><p class="tenue">{nombre}{u ? `, ${hace(u.t)}` : ''}</p>{/if}
  {/snippet}
</Cargar>

<style>p { margin: 0; } .n { display: flex; font-size: 2.3rem; line-height: 1.1; } .tenue { font-size: 0.8rem; }</style>
