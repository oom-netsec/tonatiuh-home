<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, fechas, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('proveedor', () => pedir(api.GET('/operacion/proveedor')));
  const fMes = fechas({ month: 'long', year: 'numeric', timeZone: 'UTC' }), fDia = fechas({ weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' });
  const per = (p: string) => (p.length === 7 ? fMes.format(new Date(`${p}-01T00:00:00Z`)) : fDia.format(new Date(`${p}T00:00:00Z`)).replaceAll('.', ''));
  const suma = (l: E['ProveedorPeriodo'][], k: 'sinInternet' | 'porProveedor') => l.reduce((s, x) => s + x[k], 0);
  const columnas = (): Record<string, (x: E['ProveedorPeriodo']) => number | string | null> => ({ periodo: (x) => x.periodo, medido: (x) => x.minutos, sin: (x) => x.sinInternet, prov: (x) => x.porProveedor, casa: (x) => x.enCasa, disp: (x) => x.disponibilidad, lat: (x) => x.latenciaMs, baja: (x) => x.bajadaMbps, sube: (x) => x.subidaMbps });
  const ORDEN = { mes: new Orden<E['ProveedorPeriodo']>('proveedor-mes', columnas()), dia: new Orden<E['ProveedorPeriodo']>('proveedor-dia', columnas()) }; // 1.20: cada tabla con el suyo
</script>

<Titulo titulo={r.datos?.nombre ?? di('operacion.proveedor')} nota={di('operacion.cuantoTiempoHuboInternet')}>
  {#snippet acciones()}<button class="boton" onclick={() => print()}><Icono n="imprimir" t={18} /> {di('operacion.imprimir')}</button>{/snippet}
</Titulo>
<Cargar {r} forma="cifras" esVacio={(d) => !d.dias.length && !d.meses.length} vacio={di('operacion.primerDiaApareceCerrar')}>
  {#snippet children(d)}
    {@const sin = suma(d.dias, 'sinInternet')}
    {@const tx = suma(d.dias, 'porProveedor')}
    <dl class="cifras"><div><dt>{di('operacion.sinInternet30Dias')}</dt><dd><Numero v={sin} u="min" metal /></dd></div><div><dt>{di('operacion.proveedor2')}</dt><dd><Numero v={tx} u="min" /></dd></div><div><dt>{di('operacion.casa2')}</dt><dd><Numero v={sin - tx} u="min" /></dd></div>{#if d.dias[0]}<div><dt>{di('operacion.disponibleHoy')}</dt><dd><Numero v={d.dias[0].disponibilidad} d={2} u="%" /></dd></div>{/if}</dl>
    {@const alto = Math.max(0, ...d.dias.map((x) => x.sinInternet))}{@const max = alto || 1 /* solo para la escala: lo que se dice es el de verdad */}
    <div class="dias dato" role="img" aria-label={di('operacion.minutosSinInternetDia')}>{#each [...d.dias].reverse() as x (x.periodo)}<span title={di('operacion.minSinInternetProveedor', { periodo: per(x.periodo), sinInternet: x.sinInternet, porProveedor: x.porProveedor })}><i class="tx" data-crece="y" style:transform="scaleY({x.porProveedor / max})"></i><i class="ca" style:bottom="{(x.porProveedor / max) * 100}%" style:transform="scaleY({x.enCasa / max})"></i></span>{/each}</div>
    <p class="ley dato"><span><i class="tx"></i>{di('operacion.proveedor2')}</span><span><i class="ca"></i>{di('operacion.casa2')}</span><span class="muy-tenue">{di('operacion.masAlto', { max: alto ? duracion(alto) : '0 min' })}</span></p>
    {#each [[di('operacion.mes3'), d.meses, ORDEN.mes], [di('operacion.dia3'), d.dias, ORDEN.dia]] as [t, l, o] (t)}{@const oo = o as Orden<E['ProveedorPeriodo']>}
      <section><h2>{t}</h2><div class="tabla-caja"><OrdenarPor o={oo} /><table class="tabla fichas">
        <thead><tr><CabOrden o={oo} k="periodo">{di('operacion.periodo')}</CabOrden><CabOrden o={oo} k="medido" clase="der">{di('operacion.medido')}</CabOrden><CabOrden o={oo} k="sin" clase="der">{di('operacion.sinInternet')}</CabOrden><CabOrden o={oo} k="prov" clase="der">{di('operacion.proveedor2')}</CabOrden><CabOrden o={oo} k="casa" clase="der">{di('operacion.casa3')}</CabOrden><CabOrden o={oo} k="disp" clase="der">{di('operacion.disponible')}</CabOrden><CabOrden o={oo} k="lat" clase="der">{di('operacion.latencia')}</CabOrden><CabOrden o={oo} k="baja" clase="der">{di('operacion.bajada')}</CabOrden><CabOrden o={oo} k="sube" clase="der">{di('operacion.subida')}</CabOrden></tr></thead>
        <tbody>{#each oo.ordenar(l as E['ProveedorPeriodo'][]) as x (x.periodo)}<tr><td class="principal">{per(x.periodo)}</td><td data-e={di('operacion.medido')} class="der nums">{duracion(x.minutos)}</td><td data-e={di('operacion.sinInternet')} class="der nums">{di('operacion.min', { sinInternet: num(x.sinInternet) })}</td><td data-e={di('operacion.proveedor2')} class="der nums">{num(x.porProveedor)}</td><td data-e={di('operacion.casa3')} class="der nums">{num(x.enCasa)}</td><td data-e={di('operacion.disponible')} class="der nums">{num(x.disponibilidad, 2)} %</td><td data-e={di('operacion.latencia')} class="der nums">{x.latenciaMs == null ? '—' : `${num(x.latenciaMs)} ms`}</td><td data-e={di('operacion.bajada')} class="der nums">{x.bajadaMbps == null ? '—' : `${num(x.bajadaMbps)} Mb/s`}</td><td data-e={di('operacion.subida')} class="der nums">{x.subidaMbps == null ? '—' : `${num(x.subidaMbps)} Mb/s`}</td></tr>{/each}</tbody>
      </table></div></section>
    {/each}
  {/snippet}
</Cargar>

<style>
  .cifras { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .cifras div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .dias { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 3px; height: 8rem; } .dias span { position: relative; border-bottom: 1px solid var(--filo-fuerte); } .dias i { position: absolute; inset: 0; transform-origin: bottom; } .dias .ca { inset: auto 0; height: 100%; } .tx { background: linear-gradient(180deg, var(--metal), var(--hondo)); } .ca { background: #8fa3b8; }
  .ley { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin: 0.8rem 0 3rem; font-size: 0.84rem; color: var(--t2); } .ley span { display: inline-flex; align-items: center; gap: 0.5rem; } .ley i { width: 0.8rem; height: 0.8rem; }
  section { margin-bottom: 3rem; } h2 { margin-bottom: 1rem; }
</style>
