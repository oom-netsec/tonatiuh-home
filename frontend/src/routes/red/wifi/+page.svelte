<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { enDireccion } from '#lib/estado/direccion';
  import { page } from '$app/state';
  import { bandaCanal, buscable, hace, ipUtil, num, sinDato, velocidad } from '#lib/formato';
  import { usarBloqueos, usarEquipos, usarSwitch } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import Bloqueados, { desbloquear } from '#lib/red/Bloqueados.svelte';
  import Bloquear from '#lib/red/Bloquear.svelte';
  import Movimientos from '#lib/red/Movimientos.svelte';
  import Descartes from '#lib/red/Descartes.svelte';
  import PlanoWifi from '#lib/casa/PlanoWifi.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Senal from '#lib/componentes/Senal.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';

  const rAps = usar('aps', () => pedir(api.GET('/red/wifi/aps')), 'wifi');
  const rCli = usar('clientes', () => pedir(api.GET('/red/wifi/clientes')), 'wifi');
  // 1.17: sin datos del controlador, la lista trae solo los del TP-Link; se dice arriba para no hacerla pasar por la de siempre.
  const rF = usar('fuentes', () => pedir(api.GET('/ajustes/fuentes')), 'fuentes');
  const ewcMal = $derived(rF.datos?.some((f) => f.id === 'ewc' && f.estado !== 'ok') ?? false);
  const rBlo = usarBloqueos(), fuera = $derived(new Map(rBlo.datos?.bloqueados?.map((b) => [b.mac, b]))), bloquea = $derived(sesion.puede('cambiarBloqueoWifi') && !!rBlo.datos && rBlo.datos.estado !== 'no_configurado');
  let quita = $state<string | null>(null);
  let ap = $state(page.url.searchParams.get('ap') ?? ''), q = $state(page.url.searchParams.get('q') ?? '');
  $effect(() => enDireccion({ ap, q })); // el regreso desde un equipo los conserva (1.20)
  const eq = usarEquipos(), sw = usarSwitch();
  const medidos = $derived((rCli.datos ?? []).flatMap((c) => (c.rssi === null ? [] : [c.rssi])));
  const prom = $derived(medidos.length ? Math.round(medidos.reduce((a, b) => a + b, 0) / medidos.length) : null);
  /** El punto elegido; si no, el de la sala (el que se vigilaba en la app anterior) o el que más descarta. */
  const puertoDe = (a: E['Ap']) => sw.datos?.puertos.find((p) => p.macs.some((m) => m.equipo && m.equipo === a.equipo)) ?? sw.datos?.puertos.find((p) => p.vecino?.nombre.toLowerCase() === a.nombre.toLowerCase());
  const conPuerto = $derived((rAps.datos ?? []).flatMap((a) => { const p = puertoDe(a); return p ? [{ a, p }] : []; }));
  const desc = $derived(conPuerto.find((x) => x.a.nombre === ap) ?? (ap ? undefined : [...conPuerto].sort((x, y) => (y.p.descartes ?? 0) - (x.p.descartes ?? 0))[0]));
  const CAL = { buena: di('red.buena'), regular: di('red.regular'), mala: di('red.mala'), sin_clientes: di('red.sinClientes'), sin_senal: di('red.sinSenalMedida') } as const;
  // 1.20: ordenar por columna; sin orden elegido, el de siempre (mejor señal primero)
  const orden = new Orden<E['ClienteWifi']>('wifi', { equipo: (c) => c.nombre ?? c.mac, senal: (c) => c.rssi, punto: (c) => c.ap, red: (c) => c.ssid, banda: (c) => c.banda, velocidad: (c) => c.mbps, desde: (c) => (c.desde ? Date.parse(c.desde) : null) });
  const clientes = $derived((rCli.datos ?? []).filter((c) => (!ap || c.ap === ap) && (!q || buscable(`${c.nombre ?? ''} ${c.ip ?? ''} ${c.mac} ${c.ssid ?? ''}`).includes(buscable(q)))).sort((a, b) => (b.rssi ?? -Infinity) - (a.rssi ?? -Infinity) || a.mac.localeCompare(b.mac)));
</script>

<Titulo titulo={di('red.wiFi')} nota={prom == null ? undefined : di('red.senalPromedioCasaDbm', { prom })} />

<Cargar r={rAps} forma="tarjetas" vacio={di('red.ningunPuntoAccesoContesta')}>
  {#snippet children(aps)}
    <div class="aps">
      {#each aps as a (a.nombre)}
        <button class="ap" aria-pressed={ap === a.nombre} onclick={() => (ap = ap === a.nombre ? '' : a.nombre)}>
          <span class="alto"><b>{a.nombre}</b><span class="tenue">{a.modelo}</span></span>
          <span class="gente"><Numero v={a.clientes} metal /><span class="tenue">{di('red.clientesPalabra', { n: a.clientes })}{a.senalPromedio != null ? `, ${a.senalPromedio} dBm` : ''}</span></span>
          <span class="cal {a.calidad}">{CAL[a.calidad]}</span>
          {#each a.radios as r (r.banda)}
            <span class="radio" class:off={!r.encendido}>
              <span>{r.banda}</span><span class="nums">{r.encendido ? di('red.canalMhz', { canal: r.canal ?? '?', ancho: r.anchoMhz ?? '?' }) : (r.motivoApagado ?? di('comun.v_apagado'))}</span>
              {#if r.encendido}<span class="uso"><i data-crece="x" style:transform="scaleX({(r.usoCanal ?? 0) / 100})" class:alto={(r.usoCanal ?? 0) > 60}></i></span><span class="nums pct">{r.usoCanal == null ? di('red.sinDato') : `${num(r.usoCanal)} %`}</span>{/if}
            </span>
          {/each}
        </button>
      {/each}
    </div>
  {/snippet}
</Cargar>

{#if rAps.datos && eq.datos}<PlanoWifi aps={rAps.datos} equipos={eq.datos} bind:ap />{/if}

<div class="dos">
  <section>
    {#if ewcMal}<p class="t-aviso fila" role="alert"><Icono n="aviso" t={18} /> {di('red.ewcSinDatos')}</p>{/if}
    <div class="cabeza"><h2>{ap ? di('red.en', { ap }) : di('red.clientes')}</h2><p>{di('red.clientes2', { n: clientes.length })}{#if ap}. <button class="enlace" onclick={() => (ap = '')}>{di('red.verTodos')}</button>{/if}</p></div>
    <label class="buscador"><span class="solo-lector">{di('red.buscarCliente')}</span><Icono n="buscar" t={18} /><input class="campo" bind:value={q} placeholder={di('red.nombreIpMacRed')} /></label>
    <Cargar r={rCli} forma="tabla" vacio={di('red.nadieWiFiAhora')}>
      {#snippet children()}
        <div class="tabla-caja">
          <OrdenarPor o={orden} /><table class="tabla fichas">
            <thead><tr><CabOrden o={orden} k="equipo">{di('red.equipo')}</CabOrden><CabOrden o={orden} k="senal">{di('red.senal')}</CabOrden><CabOrden o={orden} k="punto">{di('red.punto')}</CabOrden><CabOrden o={orden} k="red">{di('red.red')}</CabOrden><CabOrden o={orden} k="banda">{di('red.banda')}</CabOrden><CabOrden o={orden} k="velocidad" clase="der">{di('red.velocidad')}</CabOrden><CabOrden o={orden} k="desde" clase="der">{di('red.desde')}</CabOrden>{#if bloquea}<th><span class="solo-lector">{di('red.acciones2')}</span></th>{/if}</tr></thead>
            <tbody>
              {#each orden.ordenar(clientes) as c (c.mac)}{@const b = fuera.get(c.mac)}
                <tr>
                  <td class="principal"><span>{#if c.equipo}<a href="/equipos/{c.equipo}">{c.nombre}</a>{:else}<a class="t-aviso" href="/red/expediente/{c.mac}">{di('red.sinIdentificar')}</a>{/if}<small class="mono">{ipUtil(c.ip) ?? c.mac}</small><button class="boton chico icono plano" aria-label={di('comun.fichaWifiDe', { nombre: c.nombre ?? c.mac })} title={di('comun.fichaWifi')} onclick={() => (ui.fichaWifi = { mac: c.mac, nombre: c.nombre })}><Icono n="ap" t={16} /></button>{#if b}<span class="chip"><Icono n="candado" t={14} /> {b.tipo === 'a_mano' ? di('red.bloqueado') : b.tipo === 'del_controlador' ? di('red.exclPorControlador') : di('red.exclSinSaber')}</span>{/if}</span></td>
                  <td data-e={di('red.senal')}><a class="senal" href="/red/expediente/{c.mac}"><span class="solo-lector">{di('red.senal2', { nombre: c.nombre ?? c.mac })} </span><Senal rssi={c.rssi} calidad={c.calidad} /></a>{#if c.via === 'tplink' && c.rssi === null}<small>{di('comun.wfTplinkSinSenal')}</small>{/if}{#if c.snr !== null}<small>{di('red.snr', { snr: c.snr })}</small>{/if}</td>
                  <td data-e={di('red.punto')}>{#if c.via === 'tplink'}{di('comun.wfViaTplink')}{:else}{c.ap}{/if}</td><td data-e={di('red.red')}>{c.ssid ?? sinDato()}</td><td data-e={di('red.banda')} class="nums">{bandaCanal(c)}</td>
                  <td data-e={di('red.velocidad')} class="der nums">{velocidad(c.mbps) ?? sinDato()}</td><td data-e={di('red.desde')} class="der">{hace(c.desde)}</td>
                  {#if bloquea}<td class="der">{#if !b}{#if c.bloqueable}<button class="boton chico plano" onclick={() => (quita = c.mac)}>{di('red.bloquear')}<span class="solo-lector">: {c.nombre ?? c.mac}</span></button>{/if}{:else if b.puede && rBlo.datos?.estado === 'listo'}<button class="boton chico plano" onclick={() => desbloquear(b, () => void rBlo.cargar())}>{di('red.desbloquear')}<span class="solo-lector">: {c.nombre ?? c.mac}</span></button>{/if}</td>{/if}
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/snippet}
    </Cargar>
    <Bloqueados r={rBlo} />
  </section>
  <section>
    {#if desc}<div class="cabeza"><h2>{di('red.descartes')}</h2></div>{#key desc.p.puerto}<Descartes puerto={desc.p.puerto} nombre={desc.a.nombre} />{/key}{/if}
    <div class="cabeza"><h2>{di('red.movimientos')}</h2></div>
    <Movimientos />
  </section>
</div>

{#if quita}{#key quita}<Bloquear mac={quita} alCerrar={() => (quita = null)} />{/key}{/if}

<style>
  .aps { display: grid; grid-template-columns: repeat(auto-fit, minmax(15.5rem, 1fr)); gap: 1rem; margin-bottom: 3rem; }
  .ap { display: grid; gap: 0.5rem; padding: 1.2rem 1.3rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: linear-gradient(180deg, #111014, #0a0a0c); text-align: left; cursor: pointer; align-content: start; }
  .ap:hover { border-color: var(--hondo); } .ap[aria-pressed='true'] { border-color: var(--metal); background: linear-gradient(180deg, #1a1813, #0c0b0b); }
  .alto { display: flex; justify-content: space-between; align-items: baseline; gap: 1rem; } .alto b { font: 400 1.15rem var(--titulos); } .alto .tenue { font-size: 0.78rem; }
  .gente { display: flex; align-items: baseline; gap: 0.7rem; } .gente :global(.numero) { font-size: 2.8rem; font-weight: 300; } .gente .tenue { font-size: 0.85rem; }
  .cal { font-size: 0.85rem; } .buena { color: var(--ok); } .regular { color: var(--aviso); } .mala { color: var(--caido); } .sin_clientes, .sin_senal { color: var(--t3); }
  .radio { display: grid; grid-template-columns: 3.6rem 1fr auto; gap: 0.1rem 0.7rem; padding-top: 0.6rem; border-top: 1px solid var(--filo); font-size: 0.82rem; color: var(--t2); } .off { color: var(--t3); }
  .radio > :first-child { color: var(--t1); } .radio > :nth-child(2) { grid-column: 2 / -1; text-align: right; }
  .uso { grid-column: 1 / 3; align-self: center; height: 3px; background: var(--filo); overflow: hidden; } .uso i { display: block; height: 100%; background: var(--metal); transform-origin: left; transition: transform 700ms var(--peso); } .uso i.alto { background: var(--aviso); }
  .dos { display: grid; grid-template-columns: minmax(0, 2.1fr) minmax(0, 1fr); gap: 3rem clamp(2rem, 4vw, 5rem); }
  .buscador { position: relative; display: block; max-width: 24rem; margin-bottom: 1.2rem; } .buscador :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .buscador .campo { padding-left: 2.6rem; } .senal { text-decoration: none; }
  small { display: block; color: var(--t3); }
  @media (max-width: 1080px) { .aps { grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); } .dos { grid-template-columns: minmax(0, 1fr); } }
</style>
