<script lang="ts">
  // Ficha Wi-Fi de una MAC (contrato 1.17), como el «Client Details» del 9800: cómo está ahora, por dónde, la calidad y su historia.
  // Se abre desde el mapa, Equipos o Wi-Fi con `ui.fichaWifi`. Lo que el núcleo no da (o no le da a la pared) no se enseña.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { ui } from '#lib/estado/ui.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { bps, fechaCorta, hace, hora, momento, velocidad } from '#lib/formato';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Esqueleto from '#lib/componentes/Esqueleto.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  import { serieSenal } from './fichaWifi';

  const HORAS = 24;
  let f = $state.raw<E['FichaWifi'] | null>(null), error = $state('');
  $effect(() => {
    const p = ui.fichaWifi;
    f = null; error = '';
    if (!p) return;
    let vale = true;
    pedir(api.GET('/red/wifi/clientes/{mac}', { params: { path: { mac: p.mac }, query: { horas: HORAS } } }))
      .then((x) => { if (vale) f = x; })
      .catch((x) => { if (vale) error = x instanceof Falla ? x.message : di('comun.algoFallo2'); });
    return () => { vale = false; };
  });
  const quien = $derived(f?.nombre ?? ui.fichaWifi?.nombre ?? ui.fichaWifi?.mac ?? '');
  const titulo = $derived(di('comun.fichaWifiDe', { nombre: quien }));
  // La pared solo ve /pared: los enlaces son de quien puede abrir esas páginas.
  const abreEquipo = $derived(sesion.rol !== 'pared' && sesion.puede('equipo')), abreMac = $derived(sesion.rol !== 'pared' && sesion.puede('expedienteMac'));
  /** La historia en el orden en que pasó, con día y hora. */
  const dyh = (c: string) => `${fechaCorta(c)}, ${hora(c)}`; // siempre con el día: «hoy» no se adivina en una historia de 24 h
  const sucesos = (h: E['HistoriaWifi']) => [
    ...h.cambiosAp.map((x) => ({ t: x.cuando, clase: '', texto: di('comun.wfCambioAp', { cuando: dyh(x.cuando), de: x.de, a: x.a }) })),
    ...h.desconexiones.map((x) => ({ t: x.desde, clase: 't-aviso', texto: di('comun.wfDesconectado', { desde: dyh(x.desde), hasta: dyh(x.hasta) }) })),
    ...h.huecos.map((x) => ({ t: x.desde, clase: 'tenue', texto: di('comun.wfSinDatos', { desde: dyh(x.desde), hasta: dyh(x.hasta) }) })),
  ].sort((a, b) => Date.parse(a.t) - Date.parse(b.t));
  const CAL = { buena: () => di('comun.wfBuena'), regular: () => di('comun.wfRegular'), mala: () => di('comun.wfMala') } as const;
  const cal = (n: E['CalidadWifi']['nivel'] | undefined) => (n ? CAL[n]() : di('comun.sinDato2'));
  const CONEXION = { wifi: () => di('comun.wfConWifi'), tplink: () => di('comun.wfViaTplink'), cable: () => di('comun.wfConCable'), ninguna: () => di('comun.wfConNinguna') } as const;
  const filas = (a: E['EstadoWifi']): [string, string][] => [
    [di('comun.wfRed'), a.ssid ?? di('comun.sinDato2')], [di('comun.wfPunto'), a.ap], [di('comun.wfBanda'), [a.banda, a.canal ? di('comun.canal', { canal: a.canal }) : null].filter(Boolean).join(', ') || di('comun.sinDato2')],
    [di('comun.wfRssi'), a.rssi == null ? di('comun.sinDato2') : `${a.rssi} dBm`], [di('comun.wfSnr'), a.snr == null ? di('comun.sinDato2') : `${a.snr} dB`], [di('comun.wfVelocidad'), velocidad(a.mbps) ?? di('comun.sinDato2')],
    ...(a.ip ? [[di('comun.wfIp'), a.ip] as [string, string]] : []), [di('comun.wfDesde'), a.conectadoDesde ? `${momento(a.conectadoDesde)} (${hace(a.conectadoDesde)})` : di('comun.sinDato2')],
    ...(a.protocolo ? [[di('comun.wfProtocolo'), a.protocolo] as [string, string]] : []), ...(a.flujos ? [[di('comun.wfFlujos'), String(a.flujos)] as [string, string]] : []),
    ...(a.vlan ? [[di('comun.wfVlan'), String(a.vlan)] as [string, string]] : []), ...(a.autenticacion ? [[di('comun.wfAutenticacion'), a.autenticacion] as [string, string]] : []),
  ];
</script>

<Dialogo abierto={!!ui.fichaWifi} {titulo} alCerrar={() => (ui.fichaWifi = null)} ancho="42rem">
  <p role="status" class="solo-lector">{f ? di('comun.wfLista', { nombre: quien }) : error ? '' : di('comun.wfCargando')}</p>
  {#if error}<p class="t-aviso" role="alert">{error}</p>
  {:else if !f}<Esqueleto forma="lineas" filas={5} />
  {:else}
    <p class="tenue conexion">{CONEXION[f.conexion]()} · <span class="mono">{f.mac}</span></p>
    {#if f.ahora}{@const a = f.ahora}
      <dl class="datos">{#each filas(a) as [k, v] (k)}<div><dt>{k}</dt><dd>{v}</dd></div>{/each}</dl>
      {#if a.calidad.nivel || a.calidad.porRssi || a.calidad.porSnr}<section aria-labelledby="wf-cal" class="cal {a.calidad.nivel ?? ''}"><h3 id="wf-cal">{di('comun.wfCalidad')}</h3>
        <p><b>{cal(a.calidad.nivel)}</b>. {di('comun.wfCalidadPor', { rssi: cal(a.calidad.porRssi).toLowerCase(), snr: cal(a.calidad.porSnr).toLowerCase() })}</p>
      </section>{/if}<!-- 1.19: del TP-Link no hay señal: no se pinta una calidad vacía -->
    {/if}
    {#if f.tplink}{@const t = f.tplink}
      <dl class="datos">
        <div><dt>{di('comun.wfPunto')}</dt><dd>{di('comun.wfViaTplink')}{#if t.invitado} · {di('comun.wfInvitados')}{/if}</dd></div>
        <div><dt>{di('comun.wfBanda')}</dt><dd>{t.cableado ? di('comun.wfPorCable') : (t.banda ?? di('comun.sinDato2'))}</dd></div>
        <div><dt>{di('comun.wfRssi')}</dt><dd>{t.rssi == null ? (t.nota ?? di('comun.sinDato2')) : `${t.rssi} dBm`}</dd></div>
        <div><dt>{di('comun.wfTrafico')}</dt><dd>{di('comun.wfBajaSube', { baja: bps(t.bajadaBps), sube: bps(t.subidaBps) })}</dd></div>
        {#if t.ip}<div><dt>{di('comun.wfIp')}</dt><dd>{t.ip}</dd></div>{/if}
        {#if t.nombre}<div><dt>{di('comun.wfNombreTplink')}</dt><dd>{t.nombre}</dd></div>{/if}
      </dl>
      <p class="tenue">{di('comun.wfLeido', { hace: hace(t.leido) })}</p>
    {/if}
    {#if f.historia}{@const h = f.historia}
      <section aria-labelledby="wf-his"><h3 id="wf-his">{di('comun.wfHistoria')} <span class="tenue">{di('comun.wfUltimas', { horas: HORAS })}</span></h3>
        <ul class="sucesos">
          {#each sucesos(h) as x, i (i)}<li class={x.clase}>{x.texto}</li>{:else}<li class="tenue">{di('comun.wfNadaPaso')}</li>{/each}
        </ul>
        {#if h.senal.length}
          <Grafica series={[{ nombre: 'RSSI', serie: serieSenal(h, 'rssi', 'dBm') }]} rango={[-90, -30]} guias={[-67, -75]} decimales={0} alto={8} />
          <Grafica series={[{ nombre: 'SNR', serie: serieSenal(h, 'snr', 'dB') }]} rango={[0, 50]} guias={[25, 15]} decimales={0} alto={8} />
        {/if}
      </section>
    {/if}
    <div class="pie-dialogo">
      {#if f.equipo && abreEquipo}<a class="boton" href="/equipos/{f.equipo}" onclick={() => (ui.fichaWifi = null)}>{di('comun.wfAbrirEquipo')}</a>{/if}
      {#if abreMac}<a class="boton" href="/red/expediente/{f.mac}" onclick={() => (ui.fichaWifi = null)}>{di('comun.wfHistoriaMac')}</a>{/if}
      <button class="boton principal" onclick={() => (ui.fichaWifi = null)}>{di('comun.cerrar')}</button>
    </div>
  {/if}
</Dialogo>

<style>
  .conexion { margin: 0 0 1rem; overflow-wrap: anywhere; }
  .datos { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr)); gap: 0.7rem 1.4rem; margin: 0 0 1.2rem; }
  dt { font-size: 0.8rem; color: var(--t2); } dd { margin: 0; overflow-wrap: anywhere; }
  section { margin: 0 0 1.2rem; } h3 { font-size: 1rem; margin: 0 0 0.5rem; } h3 .tenue { font-weight: 400; font-size: 0.85rem; }
  .cal { padding: 0.6rem 0.9rem; border-left: 2px solid var(--metal); background: var(--velo); } .cal p { margin: 0; } .cal.mala { border-color: var(--caido); } .cal.regular { border-color: var(--aviso); }
  .sucesos { margin: 0 0 1rem; padding: 0; list-style: none; display: grid; gap: 0.35rem; }
</style>
