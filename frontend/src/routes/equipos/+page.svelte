<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { usarEquipos, usarPorAprobar, usarRetirados } from '#lib/estado/lecturas';
  import { usar } from '#lib/estado/recurso.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { buscable, direccion, ETAPA, hace, tipo } from '#lib/formato';
  import { borrar, reactivar } from '#lib/equipos/retiro';
  import { etiquetasDe, igual, llevaTodas, vence, type Vence } from '#lib/equipos/ficha';
  import { replaceState } from '$app/navigation';
  import { despegar } from '#lib/vuelo';
  import type { E } from '#lib/api/cliente';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Ip from '#lib/componentes/Ip.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { macFicha } from '#lib/red/fichaWifi';
  import Titulo from '#lib/componentes/Titulo.svelte';

  const activos = usarEquipos(), retirados = usarRetirados(), pa = usarPorAprobar();
  let q = $state(page.url.searchParams.get('q') ?? ''), etapa = $state<'activos' | 'retirado'>('activos'), est = $state(''), t = $state('');
  // Etiquetas y garantía se quedan en la dirección, para compartirla.
  const pide = page.url.searchParams;
  let etqs = $state.raw(pide.getAll('etiqueta').slice(0, 12).map((x) => x.slice(0, 24))), gar = $state<Vence>(pide.get('garantia') === 'pronto' ? 'pronto' : pide.get('garantia') === 'vencida' ? 'vencida' : ''), agrupa = $state(pide.get('agrupa') === 'etiqueta');
  const abiertas = untrack(() => etqs.length > 0 || agrupa);
  function anota() { const u = new URL(location.href); for (const k of ['etiqueta', 'garantia', 'agrupa']) u.searchParams.delete(k); for (const x of etqs) u.searchParams.append('etiqueta', x); if (gar) u.searchParams.set('garantia', gar); if (agrupa) u.searchParams.set('agrupa', 'etiqueta'); replaceState(u, {}); }
  const puesta = (x: string) => etqs.some((y) => igual(y) === igual(x));
  function alterna(x: string) { etqs = puesta(x) ? etqs.filter((y) => igual(y) !== igual(x)) : [...etqs, x]; anota(); }
  const r = $derived(etapa === 'retirado' ? retirados : activos);
  const estadoDe = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado;
  const tipos = $derived([...new Set((r.datos ?? []).map((e) => e.tipo))].sort((a, b) => tipo(a).localeCompare(tipo(b))));
  const PESO = { caido: 0, aviso: 1, desconocido: 2, ok: 3 };
  const pasa = (e: E['Equipo']) => (!t || e.tipo === t) && (!est || estadoDe(e) === est) && llevaTodas(e, etqs) && (!gar || vence(e) === gar)
    && (!q || buscable(`${e.nombre} ${tipo(e.tipo)} ${e.fabricante} ${e.modelo} ${e.dueno} ${e.serie ?? ''} ${(e.etiquetas ?? []).join(' ')} ${e.interfaces.map((i) => `${i.ip} ${i.ipEsperada} ${i.mac} ${i.donde}`).join(' ')}`).includes(buscable(q)));
  const lista = $derived((r.datos ?? []).filter(pasa).sort((a, b) => PESO[estadoDe(a)] - PESO[estadoDe(b)] || a.nombre.localeCompare(b.nombre)));
  const todas = $derived(etiquetasDe(r.datos ?? [])), visibles = $derived([...todas.map((x) => x.etiqueta), ...etqs.filter((x) => !todas.some((y) => igual(y.etiqueta) === igual(x)))]);
  // Un equipo con dos etiquetas sale en los dos grupos; la cuenta de arriba no lo repite.
  const grupos = $derived(agrupa ? [...etiquetasDe(lista).map((x) => ({ nombre: x.etiqueta, l: lista.filter((e) => llevaTodas(e, [x.etiqueta])) })), { nombre: '', l: lista.filter((e) => !e.etiquetas?.length) }].filter((g) => g.l.length || !lista.length) : [{ nombre: '', l: lista }]);
  const hayFiltros = $derived(!!(q || t || est || etqs.length || gar));
  function abrir(e: E['Equipo'], ev: MouseEvent) {
    if (ev.ctrlKey || ev.metaKey || ev.button) return;
    const m = (ev.currentTarget as HTMLElement).closest('tr')?.querySelector('.marco');
    if (m) despegar(e.id, m);
  }
  // La MAC de la ficha Wi-Fi (1.17): la misma regla que el mapa, con la lista del Wi-Fi.
  const rWifi = usar('clientes', () => pedir(api.GET('/red/wifi/clientes')), 'wifi');
  const conWifi = (e: E['Equipo']) => macFicha(e, rWifi.datos ?? []);
  const GRAVE = { caido: 0, aviso: 1, desconocido: 2, ok: 3 } as Record<string, number>;
  const orden = new Orden<E['Equipo']>('equipos', { equipo: (e) => e.nombre, estado: (e) => GRAVE[estadoDe(e)] ?? null, direccion: (e) => direccion(e.interfaces)?.ip ?? null, conectado: (e) => e.interfaces[0]?.donde ?? null, dueno: (e) => e.dueno || null, visto: (e) => { const v = e.interfaces.map((i) => i.vista).filter(Boolean).sort().at(-1); return v ? Date.parse(v) : null; } }); // 1.20: dentro de cada grupo
</script>

<Titulo titulo={di('equipos.equipos')}>
  {#snippet acciones()}
    {#if pa.datos?.length}<a class="boton" href="/equipos/por-aprobar"><Icono n="aviso" t={18} /> {di('equipos.aprobar', { n: pa.datos.length })}</a>{/if}
    {#if sesion.puede('crearEquipo')}<button class="boton principal" onclick={() => goto('/equipos/alta')}><Icono n="mas" t={18} /> {di('equipos.darAlta')}</button>{/if}
  {/snippet}
</Titulo>

<div class="fila filtros">
  <label class="crece buscador"><span class="solo-lector">{di('equipos.buscarEquipo')}</span><Icono n="buscar" t={18} /><input class="campo" bind:value={q} placeholder={di('equipos.nombreIpMacFabricante')} /></label>
  <label><span class="solo-lector">{di('equipos.tipo')}</span><select class="campo" bind:value={t}><option value="">{di('equipos.todosTipos')}</option>{#each tipos as x (x)}<option value={x}>{tipo(x)}</option>{/each}</select></label>
  <label><span class="solo-lector">{di('equipos.estado')}</span><select class="campo" bind:value={est}><option value="">{di('equipos.cualquierEstado')}</option><option value="ok">{di('equipos.linea')}</option><option value="aviso">{di('equipos.aviso')}</option><option value="caido">{di('equipos.caidos')}</option><option value="desconocido">{di('equipos.sinDato')}</option></select></label>
  <label><span class="solo-lector">{di('equipos.garantia')}</span><select class="campo" bind:value={gar} onchange={anota}><option value="">{di('equipos.cualquierGarantia')}</option><option value="pronto">{di('equipos.garantiaPronto')}</option><option value="vencida">{di('equipos.garantiaVencida')}</option></select></label>
  <button class="boton" aria-pressed={etapa === 'retirado'} onclick={() => (etapa = etapa === 'retirado' ? 'activos' : 'retirado')}>{di('equipos.retirados')}</button>
</div>
{#if visibles.length}<details class="plegable etqs" open={abiertas}><summary>{etqs.length ? di('equipos.etiquetasN', { n: etqs.length }) : di('equipos.etiquetas')}</summary>
  <div class="fila" role="group" aria-label={di('equipos.filtroDeEtiquetas')}>{#each visibles as x (igual(x))}<button class="chip" aria-pressed={puesta(x)} onclick={() => alterna(x)}>{#if puesta(x)}<Icono n="ok" t={14} /> {/if}{x}</button>{/each}</div>
  <label class="casilla"><input type="checkbox" bind:checked={agrupa} onchange={anota} /> {di('equipos.agrupar')}</label>
</details>{/if}

<Cargar {r} forma="tabla" filas={8}>
  {#snippet children()}
    <p class="tenue cuenta">{di('equipos.equipos2', { n: lista.length })}</p>
    {#each grupos as g (g.nombre)}
    {#if agrupa}<h2>{g.nombre || di('equipos.sinEtiqueta')} <span class="tenue">{g.l.length}</span></h2>{/if}
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas">
      <thead><tr><CabOrden o={orden} k="equipo">{di('equipos.equipo2')}</CabOrden><CabOrden o={orden} k="estado">{di('equipos.estado')}</CabOrden><CabOrden o={orden} k="direccion">{di('equipos.direccion')}</CabOrden><CabOrden o={orden} k="conectado">{di('equipos.conectado')}</CabOrden><CabOrden o={orden} k="dueno">{di('equipos.dueno')}</CabOrden><CabOrden o={orden} k="visto" clase="der">{di('equipos.visto')}</CabOrden>{#if etapa === 'retirado' && sesion.puede('reactivarEquipo')}<th></th>{/if}</tr></thead>
      <tbody>
        {#each orden.ordenar(g.l) as e (e.id)}
          <tr>
            <td class="principal"><a class="nombre" href="/equipos/{e.id}" onclick={(ev) => abrir(e, ev)}><span class="marco"><Icono n={e.icono} t={22} /></span><span><b>{e.nombre}</b><small>{tipo(e.tipo)}{e.fabricante ? `, ${e.fabricante}` : ''}</small>{#if e.etiquetas?.length}<small class="tags">{e.etiquetas.slice(0, 3).join(' · ')}{e.etiquetas.length > 3 ? ` ${di('equipos.yMas', { n: e.etiquetas.length - 3 })}` : ''}</small>{/if}</span></a>{#if conWifi(e)}<button class="boton chico icono plano ficha-w" aria-label={di('comun.fichaWifiDe', { nombre: e.nombre })} title={di('comun.fichaWifi')} onclick={() => (ui.fichaWifi = { mac: conWifi(e)!, nombre: e.nombre })}><Icono n="ap" t={16} /></button>{/if}</td>
            <td data-e={di('equipos.estado')}>{#if e.etapa === 'retirado'}<span class="muy-tenue">{ETAPA.retirado}</span>{:else}<span><Estado e={estadoDe(e)} />{#if estadoDe(e) !== 'ok' && e.estadoDesde}<small>{hace(e.estadoDesde)}</small>{/if}</span>{/if}</td>
            <td data-e={di('equipos.direccion')}><Ip interfaces={e.interfaces} nada="—" /></td>
            <td data-e={di('equipos.conectado')}>{e.interfaces[0]?.donde ?? '—'}</td>
            <td data-e={di('equipos.dueno')}>{e.dueno || '—'}</td>
            <td data-e={di('equipos.visto')} class="der">{hace(e.interfaces[0]?.vista)}</td>
            {#if etapa === 'retirado' && sesion.puede('reactivarEquipo')}<td class="der"><div class="fila botones"><button class="boton chico" onclick={() => reactivar(e)}>{di('equipos.reactivar')}</button><button class="boton chico peligro" onclick={() => borrar(e)}>{di('equipos.borrar')}</button></div></td>{/if}
          </tr>
        {:else}<tr><td colspan="7" class="tenue">{hayFiltros ? di('equipos.ningunoCoincideBuscas') : di('equipos.aquiHayEquiposTodavia')}</td></tr>{/each}
      </tbody>
    </table></div>
    {/each}
  {/snippet}
</Cargar>

<style>
  .filtros { margin-bottom: 1.4rem; } .filtros select { min-width: 11rem; }
  .buscador { position: relative; min-width: 15rem; } .buscador :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .buscador .campo { padding-left: 2.6rem; }
  .etqs { margin: -0.4rem 0 1.2rem; } .etqs .fila { gap: 0.45rem; margin-bottom: 0.6rem; } .etqs .chip { background: none; cursor: pointer; min-height: 2.2rem; } .etqs .chip[aria-pressed='true'] { border-color: var(--metal); color: var(--t1); } h2 { margin: 2rem 0 0.6rem; } h2 .tenue { font-size: 0.85rem; } .tags { color: var(--t2); }
  .cuenta { font-size: 0.85rem; margin-bottom: 1rem; }
  .nombre { display: flex; align-items: center; gap: 1rem; } .nombre b { display: block; font-weight: 500; }
  .marco { display: grid; place-items: center; width: 2.6rem; height: 2.6rem; flex: none; border: 1px solid var(--filo-fuerte); border-radius: 6px; corner-shape: bevel; color: var(--metal); background: var(--fondo-1); }
  .nombre:hover .marco { border-color: var(--metal); }
  .botones { justify-content: flex-end; gap: 0.4rem; flex-wrap: nowrap; }
  small { display: block; font-size: 0.8rem; color: var(--t3); }
</style>
