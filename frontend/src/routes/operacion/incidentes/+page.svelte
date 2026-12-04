<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, fecha, hora } from '#lib/formato';
  import { valor } from '#lib/idioma/valores';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('incidentes:30', () => pedir(api.GET('/operacion/incidentes', { params: { query: { dias: 30 } } })), 'salud');
  const ICONO: Record<E['Incidente']['causa'], string> = { puerto: 'switch', ap: 'ap', luz: 'rayo', varios: 'equipos', fijos: 'equipos', internet: 'modem', switch: 'switch', cambio: 'lapiz', ap_fuera: 'ap' };
  const min = (i: E['Incidente']) => ((i.fin ? new Date(i.fin).getTime() : Date.now()) - new Date(i.inicio).getTime()) / 60000;
</script>

<Titulo titulo={di('operacion.incidentes')} nota={di('operacion.pasoLineaTiempoPrueba')} />
<Cargar {r} forma="tabla" vacio={di('operacion.sinCaidasUltimos30')}>
  {#snippet children(l)}
    <p class="tenue">{di('operacion.n30Dias', { cuantos: di('operacion.incidentes2', { n: l.length }) })}</p>
    <ol>
      {#each l as i, k (i.id)}
        <li>
          <div class="cuando"><time datetime={i.inicio}>{fecha(i.inicio)}</time><b>{i.fin ? duracion(min(i)) : di('operacion.sigue')}</b></div>
          <div class="punto" class:sigue={!i.fin}><Icono n={ICONO[i.causa]} t={22} /></div>
          <details open={k === 0}>
            <summary><h2>{i.titulo}</h2><p class="tenue">{i.porque}</p></summary>
            <ul>{#each i.linea as x (x.cuando + x.texto)}<li><time class="nums">{hora(x.cuando)}</time><span>{x.texto}</span><span class="muy-tenue">{valor(x.fuente)}</span></li>{/each}</ul>
            <a class="boton chico" href="/operacion/tiempo?t={encodeURIComponent(new Date(new Date(i.inicio).getTime() + 6e4).toISOString())}"><Icono n="reloj" t={16} /> {di('operacion.verRedEseMomento')}</a>
          </details>
        </li>
      {/each}
    </ol>
  {/snippet}
</Cargar>

<style>
  ol > li { display: grid; grid-template-columns: 10rem 3.4rem minmax(0, 46rem); gap: 0 1.2rem; }
  .cuando { display: grid; align-content: start; justify-items: end; padding-top: 0.55rem; font-size: 0.85rem; color: var(--t2); } .cuando b { font: 400 1.25rem var(--titulos); color: var(--t1); }
  .punto { position: relative; display: grid; justify-items: center; } .punto :global(svg) { position: relative; z-index: 1; box-sizing: content-box; padding: 0.65rem; color: var(--metal); background: var(--fondo); border: 1px solid var(--filo-fuerte); } .sigue :global(svg) { color: var(--caido); border-color: var(--caido); } .punto::after { content: ''; position: absolute; top: 0; bottom: 0; width: 1px; background: var(--filo-fuerte); }
  details { padding: 0.2rem 0 3rem; } summary { cursor: pointer; list-style: none; } summary::-webkit-details-marker { display: none; } summary h2 { font-size: 1.5rem; font-weight: 300; margin-bottom: 0.3rem; } summary:hover h2 { color: var(--luz); }
  details ul { margin: 1rem 0 1.3rem; } details ul li { display: grid; grid-template-columns: 4rem 1fr auto; gap: 1rem; padding: 0.55rem 0; border-top: 1px solid var(--filo); font-size: 0.92rem; } details time { color: var(--t3); }
  @media (max-width: 700px) { ol > li { grid-template-columns: 3rem minmax(0, 1fr); } .cuando { grid-column: 2; grid-row: 1; justify-items: start; display: flex; gap: 1rem; align-items: baseline; } .cuando b { font-size: 1rem; } .punto { grid-row: 1 / 3; } details { grid-column: 2; } }
</style>
