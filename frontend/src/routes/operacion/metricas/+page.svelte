<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { replaceState } from '$app/navigation';
  import { page } from '$app/state';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { bytes, duracion, fechaCorta, num } from '#lib/formato';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { metrica } from '#lib/operacion/nombres';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Juntas from '#lib/operacion/Juntas.svelte';
  import Metrica from '#lib/operacion/Metrica.svelte';
  const rK = usar('claves', () => pedir(api.GET('/operacion/metricas')));
  const rE = usar('estadisticas:14', () => pedir(api.GET('/operacion/estadisticas', { params: { query: { dias: 14 } } })));
  let clave = $state(untrack(() => page.url.searchParams.get('clave') ?? '')), horas = $state(24);
  const actual = $derived(clave || (rK.datos?.[0] ?? ''));
  const eq = usarEquipos();
  const nombre = (k: string) => metrica(k, (id) => eq.datos?.find((e) => e.id === id)?.nombre, (mac) => eq.datos?.find((e) => e.interfaces.some((i) => i.mac === mac))?.nombre);
  const RANGO = [[6, di('operacion.seisHoras')], [24, di('operacion.dia2')], [168, di('operacion.semana')], [720, di('operacion.mes2')]] as const;
  const orden = new Orden<E['EstadisticaDia']>('metricas', { dia: (d) => d.fecha, max: (d) => d.maxClientes, nuevos: (d) => d.nuevos, saltos: (d) => d.saltos, caidas: (d) => d.caidasPuertos }); // 1.20
</script>

<Titulo titulo={di('operacion.metricas')} />
<Cargar r={rK} vacio={di('operacion.todaviaGuardaNingunaMedicion')}>
  {#snippet children(ks)}
    <div class="fila elige">
      <label class="crece"><span class="solo-lector">{di('operacion.medicion')}</span><select class="campo" value={actual} onchange={(e) => { clave = e.currentTarget.value; replaceState(`?clave=${encodeURIComponent(clave)}`, {}); }}>{#each ks as k (k)}<option value={k}>{nombre(k)}</option>{/each}</select></label>
      <div class="fila" role="group" aria-label={di('operacion.rango')}>{#each RANGO as [h, t] (h)}<button class="boton chico" aria-pressed={horas === h} onclick={() => (horas = h)}>{t}</button>{/each}</div>
    </div>
    {#key `${actual}:${horas}`}<Metrica clave={actual} {horas} nombre={nombre(actual)} />{/key}
  {/snippet}
</Cargar>
{#if rK.datos}<Juntas claves={rK.datos} {horas} />{/if}
<section>
  <h2>{di('operacion.diaDia')}</h2>
  <Cargar r={rE} vacio={di('operacion.sinDiasCerradosTodavia')}>
    {#snippet children(l)}
      <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="dia">{di('operacion.dia')}</CabOrden><CabOrden o={orden} k="max" clase="der">{di('operacion.maximoClientes')}</CabOrden><CabOrden o={orden} k="nuevos" clase="der">{di('operacion.nuevos')}</CabOrden><CabOrden o={orden} k="saltos" clase="der">{di('operacion.saltos')}</CabOrden><CabOrden o={orden} k="caidas" clase="der">{di('operacion.caidasPuerto')}</CabOrden><th>{di('operacion.puertoMasTrafico')}</th><th>{di('operacion.casa')}</th></tr></thead>
        <tbody>{#each orden.ordenar(l) as d (d.fecha)}<tr><td class="principal">{fechaCorta(`${d.fecha}T12:00:00`)}</td><td data-e={di('operacion.maximoClientes')} class="der nums">{num(d.maxClientes)}{d.horaMax ? di('operacion.aLas', { horaMax: d.horaMax }) : ''}</td><td data-e={di('operacion.nuevos')} class="der nums">{num(d.nuevos)}</td><td data-e={di('operacion.saltos')} class="der nums">{num(d.saltos)}</td><td data-e={di('operacion.caidas')} class="der nums" class:t-aviso={d.caidasPuertos > 0}>{num(d.caidasPuertos)}</td><td data-e={di('operacion.masTrafico')}>{d.topPuertos[0] ? `${d.topPuertos[0].puerto}, ${bytes(d.topPuertos[0].bytes)}` : '—'}</td><td data-e={di('operacion.casa')} class="tenue">{Object.entries(d.presenciaMin).map(([k, v]) => `${k} ${duracion(v)}`).join(', ') || '—'}</td></tr>{/each}</tbody></table></div>
    {/snippet}
  </Cargar>
</section>

<style>.elige { margin-bottom: 1.6rem; } .elige .crece { max-width: 26rem; } section { margin-top: 3.4rem; } h2 { margin-bottom: 1rem; }</style>
