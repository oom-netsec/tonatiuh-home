<script lang="ts">
  // Cómo ha salido un cambio programado. Se pide solo al abrirlo.
  import { di, idioma, REGION } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Pie from '#lib/componentes/Pie.svelte';
  import { COMO_SALIO } from './programados';
  let { id, zona }: { id: string; zona: string } = $props();
  const p = new Paginas<E['CorridaProgramada']>((cursor) => pedir(api.GET('/programadas/{programada}/corridas', { params: { path: { programada: id }, query: { limite: 30, cursor } } })));
  const f = (c: string) => new Intl.DateTimeFormat(REGION[idioma.actual], { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: zona, ...(zona === Intl.DateTimeFormat().resolvedOptions().timeZone ? {} : { timeZoneName: 'short' }) }).format(new Date(c)); // en otra zona, la dice
</script>

<details class="plegable" ontoggle={(e) => { if (e.currentTarget.open && !p.listo) void p.empezar(); }}>
  <summary>{di('red.comoHaSalido')}</summary>
  <ul>{#each p.datos as c (c.tocaba)}{@const x = COMO_SALIO[c.resultado] ?? COMO_SALIO.no_se_hizo}<li><time class="nums tenue">{f(c.tocaba)}</time> <span class={x.clase}><Icono n={x.icono} t={15} /> {x.dice()}</span>{#if c.motivo && c.resultado !== 'hecha'} <span class="tenue">{c.motivo}</span>{/if}</li>{/each}</ul>
  <Pie {p} vacio={di('red.sinCorrer')} />
</details>

<style>li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 1rem; padding: 0.45rem 0; border-bottom: 1px solid var(--filo); } span { display: inline-flex; align-items: center; gap: 0.4rem; } time { min-width: 8rem; }</style>
