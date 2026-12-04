<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, bajar, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { asiento } from '#lib/idioma/servidor';
  import { cambiosDeAsiento } from '#lib/cambios';
  import { buscable, hace, momento, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Pie from '#lib/componentes/Pie.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const v = usar('bitacora-ok', () => pedir(api.GET('/operacion/bitacora/verificacion')));
  const p = new Paginas<E['Asiento']>((cursor) => pedir(api.GET('/operacion/bitacora', { params: { query: { limite: 100, cursor } } })));
  void p.empezar();
  const detalle = (t: string) => t.replace(/ \(revisión [0-9a-f-]{36}\)$/, ''); // su número no le dice nada a quien lee
  const objeto = (t: string) => (/^[0-9a-f]{8}-[0-9a-f-]{27}$/.test(t) ? `n.º ${t.slice(-6)}` : t);
  let q = $state('');
  const lista = $derived(p.datos.filter((a) => !q || buscable(`${a.quien} ${asiento(a.que)} ${a.objeto ?? ''} ${a.detalle} ${a.desde}`).includes(buscable(q))));
  const orden = new Orden<E['Asiento']>('bitacora', { n: (a) => a.n, cuando: (a) => Date.parse(a.cuando), quien: (a) => a.quien, que: (a) => asiento(a.que) }); // 1.20: ordena lo cargado
</script>

<Titulo titulo={di('operacion.bitacora')} nota={di('operacion.cadaRenglonLlevaHuella')}>
  {#snippet acciones()}{#if sesion.puede('exportarBitacora')}<button class="boton" onclick={() => ui.intentar(() => bajar('/operacion/bitacora/exportar', 'bitacora.ndjson'))}><Icono n="bajar" t={18} /> {di('operacion.exportar')}</button>{/if}{/snippet}
</Titulo>
<Cargar r={v}>{#snippet children(x)}
  <div class="sello" class:mal={!x.integra}><Icono n={x.integra ? 'ok' : 'caido'} t={30} /><div><h2>{x.integra ? di('operacion.integra') : di('operacion.rotaRenglon', { primeraFalla: x.primeraFalla })}</h2><p class="tenue">{di('operacion.renglonesVerificada', { renglones: num(x.renglones), verificada: hace(x.verificada) })}</p></div></div>
{/snippet}</Cargar>
<label class="buscador"><span class="solo-lector">{di('operacion.buscarCargado')}</span><Icono n="buscar" t={18} /><input class="campo" bind:value={q} placeholder={di('operacion.buscarVe')} /></label>
<div class="tabla-caja">{#if orden.col}<p class="tenue">{di('comun.ordenaLoCargado')}</p>{/if}<OrdenarPor o={orden} /><table class="tabla fichas">
  <thead><tr><CabOrden o={orden} k="n" clase="der">{di('operacion.renglon')}</CabOrden><CabOrden o={orden} k="cuando">{di('operacion.cuando')}</CabOrden><CabOrden o={orden} k="quien">{di('operacion.quien')}</CabOrden><CabOrden o={orden} k="que">{di('operacion.que')}</CabOrden><th>{di('operacion.antesDespues')}</th><th>{di('operacion.resultado')}</th><th>{di('operacion.huella')}</th></tr></thead>
  <tbody>{#each orden.ordenar(lista) as a (a.n)}<tr>
    <td class="der nums muy-tenue" data-e={di('operacion.renglon')}>{a.n}</td><td data-e={di('operacion.cuando')} class="nums">{momento(a.cuando)}</td><td data-e={di('operacion.quien')}><span>{a.quien}<small class="mono">{a.desde}</small></span></td><td data-e={di('operacion.que')}><span>{asiento(a.que)}{#if a.objeto}<small title={a.objeto}>{objeto(a.objeto)}</small>{/if}</span></td>
    <td data-e={di('operacion.antesDespues')}>{#each cambiosDeAsiento(a.antes, a.despues) as c (c.k)}<span class="ad">{#if c.k}<span class="muy-tenue">{c.k}</span>{/if}<s>{c.a}</s> <Icono n="flecha" t={12} /> {c.d}</span>{:else}—{/each}</td>
    <td data-e={di('operacion.resultado')}><span class="res" class:t-caido={!a.ok}><Icono n={a.ok ? 'ok' : 'caido'} t={15} /> {detalle(a.detalle) || (a.ok ? di('operacion.hecho') : di('operacion.hizo'))}</span></td><td data-e={di('operacion.huella')} class="mono muy-tenue" title={a.hash}>{a.hash.slice(0, 10)}</td></tr>{/each}</tbody>
</table></div>
<Pie {p} vacio={di('operacion.bitacoraEstaVacia')} />

<style>
  .sello { display: flex; align-items: center; gap: 1.2rem; margin-bottom: 2.2rem; color: var(--ok); } .sello h2 { color: var(--t1); font-size: 1.7rem; font-weight: 300; } .sello p { margin: 0.1rem 0 0; } .mal { color: var(--caido); }
  .buscador { position: relative; display: block; max-width: 28rem; margin-bottom: 1.6rem; } .buscador :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .buscador .campo { padding-left: 2.6rem; }
  small { display: block; color: var(--t3); font-size: 0.8rem; } .ad, .res { display: inline-flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; } .ad s { color: var(--t3); }
</style>
