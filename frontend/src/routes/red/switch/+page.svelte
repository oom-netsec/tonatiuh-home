<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarSwitch, usarSwitches } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { bps, duracion, num, sumar } from '#lib/formato';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { valor, valorPoe } from '#lib/idioma/valores';
  import { curso } from '#lib/estado/curso.svelte';
  import { pedirAccion } from '#lib/red/acciones';
  import Frente from '#lib/red/Frente.svelte';
  import DetallePuerto from '#lib/red/DetallePuerto.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import ElegirSwitch from '#lib/red/ElegirSwitch.svelte';
  import { deSw, elegido as swDe, llave } from '#lib/red/switches';

  const clave = swDe(page.url), r = usarSwitch(clave), eq = usarEquipos(), lista = usarSwitches(); // el layout lo vuelve a armar si cambia el switch
  const disp = usar(llave('acciones', clave), () => pedir(api.GET('/acciones', { params: { query: deSw(clave) } })), 'switch');
  // Por qué no se escribe en este switch: lo dice el renglón de «guardar» o, si el núcleo no lo manda (solo se lee), el motivo que comparten todos los puertos.
  const delSwitch = $derived(disp.datos?.find((d) => d.puerto === null));
  const motivoSw = $derived(delSwitch ? delSwitch.motivoNo : disp.datos?.length && disp.datos.every((d) => d.motivoNo && d.motivoNo === disp.datos![0]!.motivoNo) ? disp.datos[0]!.motivoNo : null);
  const noGuarda = $derived(disp.datos && !delSwitch?.acciones.includes('guardar') ? (motivoSw ?? di('red.switchNoPermite')) : undefined);
  const nombre = $derived(clave ? lista.datos?.find((s) => s.clave === clave)?.nombre : undefined);
  let elegido = $state<string | null>(page.url.searchParams.get('puerto'));
  const conVivo = (p: E['Puerto']): E['Puerto'] => { const t = vivo.trafico.get(llave(p.puerto, clave)); return t ? { ...p, entradaBps: t.entradaBps, salidaBps: t.salidaBps } : p; };
  const puertos = $derived((r.datos?.puertos ?? []).map(conVivo));
  const sel = $derived(puertos.find((p) => p.puerto === elegido) ?? null);
  const arriba = $derived(puertos.filter((p) => p.estado === 'arriba').length);
  const total = $derived(sumar(puertos.map((p) => p.entradaBps)));
  const orden = new Orden<E['Puerto']>('switch', { puerto: (p) => p.puerto, conectado: (p) => p.descripcion, enlace: (p) => (p.estado === 'arriba' ? p.mbps : null), vlan: (p) => p.vlan, entra: (p) => p.entradaBps, sale: (p) => p.salidaBps, poe: (p) => p.poe?.watts ?? null, errores: (p) => p.errores, descartes: (p) => p.descartes }); // 1.20
</script>

<Titulo titulo={di('red.switch')}>
  {#snippet acciones()}
    {#if r.datos && sesion.puede('ejecutarAccion')}<button class="boton" class:principal={r.datos.sinGuardar} disabled={!!curso.motivo || !!noGuarda} title={curso.motivo ?? noGuarda} onclick={() => r.datos && pedirAccion('guardar', null, r.datos, undefined, clave)}><Icono n="guardar" t={18} /> {di('red.guardarSwitch')}</button>{/if}
  {/snippet}
</Titulo>
<ElegirSwitch />
{#if motivoSw}<p class="t-aviso fila"><Icono n="candado" t={18} /> {motivoSw}</p>{/if}

<Cargar {r} forma="cifras">
  {#snippet children(sw)}
    {#if sw.error}<p class="t-aviso fila"><Icono n="aviso" t={18} /> {di('red.ultimaLecturaFallo', { error: sw.error })}</p>{/if}
    {#if sw.sinGuardar}<p class="t-aviso fila"><Icono n="aviso" t={18} /> {di('red.hayCambiosSinGuardar')}</p>{/if}
    <dl class="cifras">
      <div><dt>{di('red.pasandoAhora')}</dt><dd><Numero v={total === null ? null : total / 1e6} d={0} u="Mb/s" metal /></dd></div>
      <div><dt>{di('red.puertosArriba')}</dt><dd><Numero v={arriba} u={di('red.de2', { cuantos: puertos.length })} /></dd></div>
      <div><dt>{di('red.temperatura')}</dt><dd><Numero v={sw.temperatura} u="°C" /></dd></div>
      <div><dt>{di('red.procesador')}</dt><dd><Numero v={sw.cpu} u="%" /></dd></div>
      <div><dt>{di('red.poeUsado')}</dt><dd><Numero v={sw.poeUsadoW} d={1} u={di('red.w', { poePresupuestoW: num(sw.poePresupuestoW) })} /></dd></div>
      <div><dt>{di('red.encendido')}</dt><dd class="txt">{sw.encendidoS == null ? di('red.sinDato') : duracion(sw.encendidoS / 60)}</dd></div>
      <div><dt>{di('red.cambiosStp')}</dt><dd><Numero v={sw.stpCambios} /></dd></div>
    </dl>

    <Frente {puertos} placa={clave ? (nombre ?? clave) : undefined} bind:elegido />

    {#if sel}
      <DetallePuerto p={sel} {sw} equipos={eq.datos ?? []} disponible={disp.error ? undefined : disp.datos?.find((d) => d.puerto === sel.puerto)} sinLista={disp.error?.message} alCerrar={() => (elegido = null)} />
    {:else}
      <div class="tabla-caja">
        <OrdenarPor o={orden} /><table class="tabla fichas">
          <thead><tr><CabOrden o={orden} k="puerto">{di('red.puerto2')}</CabOrden><CabOrden o={orden} k="conectado">{di('red.conectado')}</CabOrden><CabOrden o={orden} k="enlace">{di('red.enlace')}</CabOrden><CabOrden o={orden} k="vlan">{di('red.vlan')}</CabOrden><CabOrden o={orden} k="entra" clase="der">{di('red.entra')}</CabOrden><CabOrden o={orden} k="sale" clase="der">{di('red.sale')}</CabOrden><CabOrden o={orden} k="poe" clase="der">{di('red.poe')}</CabOrden><CabOrden o={orden} k="errores" clase="der">{di('red.errores')}</CabOrden><CabOrden o={orden} k="descartes" clase="der">{di('red.descartes')}</CabOrden></tr></thead>
          <tbody>
            {#each orden.ordenar(puertos) as p (p.puerto)}
              <tr>
                <td class="principal"><button class="enlace" onclick={() => (elegido = p.puerto)}>{p.puerto}</button></td>
                <td data-e={di('red.conectado')}>{p.descripcion || di('red.sinDescripcion')}</td>
                <td data-e={di('red.enlace')}>{#if p.estado === 'arriba'}<span class:t-aviso={p.lento}>{di('red.mbS', { mbps: num(p.mbps), lento: p.lento ? di('red.lento') : '' })}</span>{:else}<span class="muy-tenue">{valor(p.estado)}</span>{/if}</td>
                <td data-e={di('red.vlan')} class="nums">{p.troncal ? di('red.troncal') : (p.vlan ?? '—')}</td>
                <td data-e={di('red.entra')} class="der nums">{bps(p.entradaBps)}</td>
                <td data-e={di('red.sale')} class="der nums">{bps(p.salidaBps)}</td>
                <td data-e={di('red.poe')} class="der nums">{p.poe ? (p.poe.watts ? `${num(p.poe.watts, 1)} W` : valorPoe(p.poe.estado)) : '—'}</td>
                <td data-e={di('red.errores')} class="der nums" class:t-aviso={!!p.errores}>{num(p.errores)}</td>
                <td data-e={di('red.descartes')} class="der nums" class:t-aviso={!!p.descartes}>{num(p.descartes)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  {/snippet}
</Cargar>

<style>
  td.principal .enlace { min-height: 24px; display: inline-flex; align-items: center; } /* objetivo de 24 px (WCAG 2.5.8) */
  .cifras { display: flex; flex-wrap: wrap; gap: 1.4rem clamp(1.6rem, 3.4vw, 4rem); align-items: flex-end; margin: 0 0 2.4rem; }
  dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.7rem; line-height: 1.2; } .txt { font-family: var(--titulos); }
  .cifras div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .tabla-caja { margin-top: 2.4rem; }
</style>
