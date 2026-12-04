<script lang="ts">
  import { sePuedeBloquear } from './fichaWifi';
  // Un cliente o una MAC sin alta: dónde está, su señal de 24 h, lo que ha hecho y su historia.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { bandaCanal, hace, ipUtil, sinDato, velocidad } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Senal from '#lib/componentes/Senal.svelte';
  import Historia from '#lib/equipos/Historia.svelte';
  import Bloquear from './Bloquear.svelte';
  import Movimientos from './Movimientos.svelte';
  let props: { mac: string } = $props();
  const mac = untrack(() => props.mac);
  const eq = usarEquipos();
  let bloquea = $state(false);
  const rCli = usar('clientes', () => pedir(api.GET('/red/wifi/clientes')), 'wifi');
  // sin señal guardada (va por cable, o nunca estuvo en el Wi-Fi) no hay gráfica: no es un error
  const rSenal = usar<E['Serie'] | { puntos: [] }>(`rssi:${mac}`, async () => { try { return await pedir(api.GET('/operacion/metricas/{clave}', { params: { path: { clave: `wifi.${mac}.rssi` }, query: { horas: 24 } } })); } catch (f) { if (f instanceof Falla && f.estado === 404) return { puntos: [] }; throw f; } }, 'wifi');
  const rExp = usar(`expediente-mac:${mac}`, () => pedir(api.GET('/red/expediente/{mac}', { params: { path: { mac }, query: { dias: 7 } } })), 'wifi');
  const e = $derived(eq.datos?.find((x) => x.interfaces.some((i) => i.mac === mac)));
  const c = $derived(rCli.datos?.find((x) => x.mac === mac));
</script>

<header>
  <a class="enlace vuelta" href="/red/wifi">{di('red.wiFi')}</a>
  <div class="fila entre">
    <div><h1><Letras texto={e?.nombre ?? c?.nombre ?? di('red.sinIdentificar')} /></h1><p class="mono tenue">{mac}</p></div>
    <div class="fila">{#if e}<a class="boton" href="/equipos/{e.id}">{di('red.abrirExpediente')}</a>{:else if eq.datos && sesion.puede('crearEquipo')}<a class="boton principal" href="/equipos/alta?mac={mac}"><Icono n="mas" t={18} /> {di('red.darAlta')}</a>{/if}{#if sesion.puede('cambiarBloqueoWifi') && sePuedeBloquear(mac, rCli.datos ?? [])}<button class="boton" onclick={() => (bloquea = true)}><Icono n="candado" t={18} /> {di('red.bloquearPuntos')}</button>{/if}</div>
  </div>
  <hr class="horizonte" />
</header>
<div class="cols">
  <section>
    <h2>{di('red.ahora')}</h2>
    <Cargar r={rCli} esVacio={() => !c} vacio={di('red.estaWiFiAhora')}>{#snippet children()}{#if c}
      <dl class="datos">
        <div><dt>{di('red.punto')}</dt><dd>{c.ap}</dd></div><div><dt>{di('red.senal')}</dt><dd><Senal rssi={c.rssi} calidad={c.calidad} /></dd></div><div><dt>{di('red.ruido')}</dt><dd>{c.snr === null ? sinDato() : `SNR ${c.snr}`}</dd></div><div><dt>{di('red.red')}</dt><dd>{c.ssid ?? sinDato()}</dd></div>
        <div><dt>{di('red.banda')}</dt><dd>{bandaCanal(c)}</dd></div><div><dt>{di('red.velocidad')}</dt><dd>{velocidad(c.mbps) ?? sinDato()}</dd></div><div><dt>{di('red.direccion')}</dt><dd class="mono">{ipUtil(c.ip) ?? di('red.sinIp')}</dd></div><div><dt>{di('red.conectado')}</dt><dd>{hace(c.desde)}</dd></div>
      </dl>
    {/if}{/snippet}</Cargar>
    <h2>{di('red.movimientos')}</h2>
    <Movimientos objeto={mac} limite={20} vacio={di('red.haEntradoNiSalido')} />
  </section>
  <section>
    <div class="cabeza"><h2>{di('red.senal')}</h2><p>{di('red.ultimas24Horas')}</p></div>
    <Cargar r={rSenal} vacio={di('red.sinSenalGuardada')} esVacio={(s) => !s.puntos.length}>{#snippet children(s)}<Grafica series={[{ nombre: di('red.senal'), serie: s as E['Serie'] }]} rango={[-90, -30]} guias={[-67, -75]} decimales={0} alto={12} /><p class="tenue pie">{di('red.buenaDesde67Dbm')}</p>{/snippet}</Cargar>
    <div class="cabeza"><h2>{di('red.historia')}</h2><p>{di('red.ultimos7Dias')}</p></div>
    <Cargar r={rExp}>{#snippet children(x)}<Historia {x} />{/snippet}</Cargar>
  </section>
</div>

{#if bloquea}<Bloquear {mac} alCerrar={() => (bloquea = false)} />{/if}

<style>
  header { padding: clamp(1.2rem, 3vh, 2.4rem) 0 2rem; } .vuelta { display: inline-block; margin-bottom: 1.2rem; } header p { margin: 0.4rem 0 1.6rem; }
  .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); gap: 2.6rem clamp(2rem, 5vw, 5.5rem); } h2 { margin: 0 0 0.6rem; } .datos { margin: 0 0 2.4rem; }
  .datos div { display: grid; grid-template-columns: 8rem 1fr; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; } .cabeza { margin-top: 0.6rem; } .pie { font-size: 0.82rem; margin-bottom: 2.6rem; }
  @media (max-width: 980px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
