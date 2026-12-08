<script lang="ts">
  import { di, idioma } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('guias', () => pedir(api.GET('/equipos/guias', { params: { query: { idioma: idioma.actual } } })));
</script>

<Titulo titulo={di('equipos.guias')} nota={di('equipos.hacerCuandoAlgoAnda')} />
<Cargar {r} forma="tarjetas" vacio={di('equipos.todaviaHayGuias')}>
  {#snippet children(l)}
    <div class="guias">{#each l as g, gi (gi)}<section><h2>{g.equipo}</h2><ol>{#each g.pasos as p, pi (pi)}<li>{p}</li>{/each}</ol></section>{/each}</div>
  {/snippet}
</Cargar>

<style>
  .guias { display: grid; grid-template-columns: repeat(auto-fill, minmax(19rem, 1fr)); gap: 3rem clamp(2rem, 4vw, 5rem); }
  h2 { padding-bottom: 0.8rem; border-bottom: 1px solid var(--filo-fuerte); }
  ol { counter-reset: p; } li { counter-increment: p; display: grid; grid-template-columns: 2.6rem 1fr; padding: 0.9rem 0; border-bottom: 1px solid var(--filo); } li::before { content: counter(p); font: 300 1.5rem/1 var(--titulos); color: var(--metal); }
</style>
