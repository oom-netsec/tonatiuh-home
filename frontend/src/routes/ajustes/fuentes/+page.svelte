<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, hace } from '#lib/formato';
  import { FUENTE } from '#lib/operacion/nombres';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  // 0.2: los aparatos configurados desde la interfaz, para cambiarlos (solo admin).
  const rB = sesion.puede('ponerBloqueConector') ? usar('bloques-conector', () => pedir(api.GET('/conectores/bloques')), 'conectores') : null;
  const rearme = (b: E['BloqueConector']) => (b.rearme.estado === 'al_dia' ? di('ajustes.rearmeAlDia') : b.rearme.estado === 'pendiente' ? di('ajustes.rearmePendiente') : di('ajustes.rearmeFallo', { error: b.rearme.error ?? '' }));
  const r = usar('fuentes', () => pedir(api.GET('/ajustes/fuentes')), 'fuentes');
  const cada = (s: number) => (s < 60 ? `${s} s` : duracion(s / 60));
  const GRAVE = { caido: 0, aviso: 1, desconocido: 2, ok: 3 } as Record<string, number>;
  const orden = new Orden<E['Fuente']>('fuentes', { fuente: (f) => FUENTE[f.id] ?? f.id, estado: (f) => GRAVE[f.estado] ?? null, cada: (f) => f.cadaS, ultima: (f) => (f.ultimaBuena ? Date.parse(f.ultimaBuena) : null), detalle: (f) => f.error }); // 1.20
</script>

<Titulo titulo={di('ajustes.fuentes')} nota={di('ajustes.dondeLeeTonatiuhCada')} />
<Cargar {r} forma="tabla" vacio={di('ajustes.ningunRecolectorHaReportado')}>{#snippet children(l)}
  <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="fuente">{di('ajustes.fuente')}</CabOrden><CabOrden o={orden} k="estado">{di('ajustes.estado')}</CabOrden><CabOrden o={orden} k="cada" clase="der">{di('ajustes.leeCada')}</CabOrden><CabOrden o={orden} k="ultima" clase="der">{di('ajustes.ultimaBuena')}</CabOrden><CabOrden o={orden} k="detalle">{di('ajustes.detalle')}</CabOrden></tr></thead>
    <tbody>{#each orden.ordenar(l) as f (f.id)}<tr><td class="principal">{FUENTE[f.id] ?? f.id}</td><td data-e={di('ajustes.estado')}><Estado e={f.estado} /></td><td data-e={di('ajustes.leeCada')} class="der nums">{cada(f.cadaS)}</td><td data-e={di('ajustes.ultimaBuena')} class="der">{hace(f.ultimaBuena)}</td><td data-e={di('ajustes.detalle')} class:t-aviso={!!f.error}>{f.error ?? f.nota ?? '—'}</td></tr>{/each}</tbody></table></div>
{/snippet}</Cargar>
{#if rB}
  <section class="aparatos">
    <div class="fila cab"><h2>{di('ajustes.aparatosConfigurados')}</h2><a class="boton" href="/equipos/aparatos/agregar">{di('equipos.agregarAparato')}</a></div>
    <Cargar r={rB} vacio={di('ajustes.ningunAparatoConfigurado')}>{#snippet children(l)}
      <ul>{#each l as b (b.id)}<li><b class="mono">{b.id}</b><span class:t-caido={b.rearme.estado === 'fallo'} class="tenue">{rearme(b)} · {hace(b.cambiado)}</span><a class="enlace" href="/equipos/aparatos/agregar?conector={b.id}" aria-label={di('ajustes.configurarN', { nombre: b.id })}>{di('ajustes.configurar')}</a></li>{/each}</ul>
    {/snippet}</Cargar>
  </section>
{/if}

<style>
  .aparatos { margin-top: 3rem; } .cab { justify-content: space-between; align-items: center; margin-bottom: 1rem; }
  .aparatos li { display: flex; flex-wrap: wrap; gap: 0.4rem 1.4rem; align-items: baseline; padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .aparatos li .enlace { margin-left: auto; }
</style>
