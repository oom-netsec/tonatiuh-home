<script lang="ts">
  // Un día de presencia: cuándo estuvo en casa y en qué piso.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { PISOS } from '#lib/casa/iso';
  import { hora, momento } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import LineaDia from './LineaDia.svelte';
  import Perdido from './Perdido.svelte';
  let { equipo }: { equipo: string } = $props();
  const r = untrack(() => { const e = equipo; return usar(`presencia:${e}`, () => pedir(api.GET('/casa/presencia/{equipo}', { params: { path: { equipo: e }, query: { horas: 24 } } })), 'wifi'); });
  const todos = usar('presencia', () => pedir(api.GET('/casa/presencia')), 'wifi');
  const yo = $derived(todos.datos?.find((p) => p.equipo === equipo));
  const piso = (p: string | null) => PISOS.find((x) => x.id === p)?.titulo ?? di('equipos.casa');
</script>

<div class="cabeza"><h2>{di('equipos.presencia')}</h2><p>{di('equipos.ultimoDia')} <a href="/equipos/presencia">{di('equipos.todos')}</a></p></div>
{#if yo}<Perdido vista={yo.vista} />{/if}
<Cargar {r} vacio={di('equipos.sinDatosPresencia')}>
  {#snippet children(l)}
    <LineaDia {l} />
    <ul>{#each [...l].reverse() as t (t.desde)}<li><span class="nums">{momento(t.desde)} a {hora(t.hasta)}</span><span class="crece der">{t.enCasa ? piso(t.piso) : di('equipos.fuera')}</span></li>{/each}</ul>
  {/snippet}
</Cargar>

<style>
  .cabeza h2 { margin: 0; } ul { margin-top: 0.6rem; }
  li { display: flex; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; }
</style>
