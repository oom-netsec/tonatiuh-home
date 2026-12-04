<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { PISOS } from '#lib/casa/iso';
  import { hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import LineaDia from '#lib/equipos/LineaDia.svelte';
  import Perdido from '#lib/equipos/Perdido.svelte';
  // todos juntos: quién está, en qué piso, y su día a la misma escala
  const r = usar('presencia-dia', async () => {
    const l = await pedir(api.GET('/casa/presencia'));
    return Promise.all(l.map(async (p) => ({ ...p, dia: await pedir(api.GET('/casa/presencia/{equipo}', { params: { path: { equipo: p.equipo }, query: { horas: 24 } } })).catch(() => null) })));
  }, 'wifi');
  const piso = (p: string | null) => PISOS.find((x) => x.id === p)?.titulo;
</script>

<Titulo titulo={di('equipos.presencia')} nota={di('equipos.quienEstaCasaUltimo')} />
<Cargar {r} forma="tabla" vacio={di('equipos.nadieListaPresenciaMarca')}>
  {#snippet children(l)}
    <div class="todos">{#each l as p (p.equipo)}
      <article class:fuera={!p.enCasa}>
        <div class="fila entre"><h2><Icono n={p.enCasa ? 'casa' : 'salir'} t={20} /> <a href="/equipos/{p.equipo}">{p.nombre}</a></h2><b>{p.enCasa ? (piso(p.piso) ?? di('equipos.casa')) : di('equipos.fuera')}</b></div>
        <p class="tenue">{p.enCasa ? p.donde : p.vista ? di('equipos.visto3', { vista: hace(p.vista) }) : di('equipos.nuncaVisto')}</p>
        <Perdido vista={p.vista} />
        {#if p.dia}<LineaDia l={p.dia} />{:else}<p class="tenue">{di('equipos.sinDia')}</p>{/if}
      </article>
    {/each}</div>
    <p class="leyenda">{#each PISOS as p, i (p.id)}<span><i class="p{i}"></i>{p.titulo}</span>{/each}</p>
  {/snippet}
</Cargar>

<style>
  article { padding: 1.6rem 0; border-bottom: 1px solid var(--filo); } h2 { display: flex; align-items: center; gap: 0.8rem; font-size: 1.35rem; font-weight: 400; } h2 a { text-decoration: none; } h2 a:hover { color: var(--luz); } b { font: 400 1.35rem var(--titulos); } .fuera b, .fuera h2 { color: var(--t2); } article > p { margin: 0.3rem 0 0.9rem; }
  .leyenda { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin-top: 1.2rem; font-size: 0.82rem; color: var(--t2); } .leyenda span { display: inline-flex; align-items: center; gap: 0.5rem; } .leyenda i { width: 0.8rem; height: 0.8rem; background: var(--hondo); } .leyenda .p1 { background: var(--metal); } .leyenda .p2 { background: #8fa3b8; }
</style>
