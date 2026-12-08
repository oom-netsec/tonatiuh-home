<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { usarDiagrama, usarEquipos, usarResumen, usarSwitch } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { duracion, fechas, hace, momento, num, tasa } from '#lib/formato';
  import Estado from '#lib/componentes/Estado.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import { PISOS } from './iso';
  import CasaIso from './CasaIso.svelte';
  const rEq = usarEquipos(), rD = usarDiagrama(), rR = usarResumen(), rS = usarSwitch();
  const rAps = usar('aps', () => pedir(api.GET('/red/wifi/aps')), 'wifi');
  const rB = usar('bambu', () => pedir(api.GET('/equipos/bambu')), 'bambu');
  const rC = usar('camaras', () => pedir(api.GET('/camaras')), 'inventario');
  const rH = usar('salud', () => pedir(api.GET('/operacion/salud')), 'salud');
  const rT = usar('proveedor', () => pedir(api.GET('/operacion/proveedor')), 'proveedor');
  const peor = $derived(rH.datos?.find((h) => h.nivel === 'problema'));
  const piso = (p: string | null) => PISOS.find((x) => x.id === p)?.titulo;
  const r = $derived(vivo.resumen ?? rR.datos), net = $derived(vivo.internet ?? r?.internet), b = $derived(vivo.bambu ?? rB.datos);
  const estadoDe = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado;
  const malos = $derived((rEq.datos ?? []).filter((e) => e.etapa === 'en_uso' && ['caido', 'aviso'].includes(estadoDe(e))));
  const frase = $derived(net?.enLinea === false ? di('casa.sinInternet') : !r ? di('casa.leyendoCasa') : r.problemas ? di('casa.equiposPidenAtencion', { n: r.problemas }) : r.estado === 'ok' ? di('casa.todoOrden') : di('casa.hayCosasRevisar'));
  const baja = $derived(tasa(net?.consumoBajadaBps));
  // El reloj cambia una vez por minuto, justo al minuto: entre uno y otro no se dibuja.
  let ahora = $state(new Date());
  $effect(() => { let t: ReturnType<typeof setTimeout>; const paso = () => { ahora = new Date(); t = setTimeout(paso, 60_000 - (Date.now() % 60_000) + 20); }; paso(); return () => clearTimeout(t); });
  // Un dato viejo en la pared es un dato falso: «hoy» solo si es de hoy; el switch, con cada lectura y solo si contestó.
  const fecha = $derived(`${ahora.getFullYear()}-${String(ahora.getMonth() + 1).padStart(2, '0')}-${String(ahora.getDate()).padStart(2, '0')}`);
  const hoy = $derived(rT.error ? undefined : rT.datos?.dias.find((d) => d.periodo === fecha)), sw = $derived(rS.error || rS.datos?.error ? null : rS.datos);
  $effect(() => { void fecha; refrescar('proveedor'); });
  $effect(() => { const no = [vivo.al('trafico', () => refrescar('switch')), vivo.al('internet', () => refrescar('proveedor'))]; return () => no.forEach((f) => f()); });
  const dia = fechas({ weekday: 'long', day: 'numeric', month: 'long' });
</script>

<main class="pared">
  <div class="escena"><CasaIso equipos={rEq.datos ?? []} enlaces={rD.datos?.enlaces} trafico={r?.trafico} {estadoDe} sinMandos /></div>
  <section class="izq">
    <p class="dia">{dia.format(ahora)}</p>
    <p class="hora" aria-label={di('casa.hora')}><span class="min">{#each String(ahora.getHours()).padStart(2, '0') as c, i (i)}<Numero v={Number(c)} />{/each}</span><span>:</span><span class="min">{#each String(ahora.getMinutes()).padStart(2, '0') as c, i (i)}<Numero v={Number(c)} />{/each}</span></p>
    <h1><Letras texto={frase} /></h1>
    <dl class="cifras">
      <div class="mayor"><dt>{di('casa.bajando')}</dt><dd><Numero v={baja.v} d={baja.d} u={baja.u} metal /></dd></div>
      <div><dt>{di('casa.internet')}</dt><dd class:t-caido={net?.enLinea === false}>{net ? (net.enLinea ? di('casa.bien') : net.enLinea === false ? di('casa.caido') : di('comun.sinDato2')) : '—'}{#if hoy}<small>{di('casa.hoy', { disponibilidad: num(hoy.disponibilidad, 2) })}</small>{/if}</dd></div>
      <div><dt>{di('casa.latencia')}</dt><dd><Numero v={net?.latenciaMs} u="ms" /></dd></div>
      <div><dt>{di('casa.wiFi')}</dt><dd><Numero v={r?.clientes} /></dd></div>
      <div><dt>{di('casa.nuevosHoy')}</dt><dd><Numero v={r?.desconocidosHoy} /></dd></div>
      <div><dt>{di('casa.switch')}</dt><dd><Numero v={sw?.temperatura} u="°C" /></dd></div>
      <div><dt>{di('casa.procesador')}</dt><dd><Numero v={sw?.cpu} u="%" /></dd></div>
      <div><dt>{di('casa.poe')}</dt><dd><Numero v={sw?.poeUsadoW} d={1} u="W" /></dd></div>
    </dl>
  </section>
  <section class="lateral">
    <div><h2>{di('casa.atender')}</h2>{#if peor}<p class="peor">{peor.nombre ?? peor.objeto}: {peor.que}</p>{/if}<ul>{#each [...malos].sort((a, b) => (estadoDe(a) === 'caido' ? 0 : 1) - (estadoDe(b) === 'caido' ? 0 : 1)).slice(0, 3) as e (e.id)}<li><Estado e={estadoDe(e)} texto={false} /><span class="crece">{e.nombre}</span><span class="tenue">{hace(vivo.desdeDe(e))}</span></li>{:else}<li class="tenue">{rH.datos?.length ? di('casa.nadaCaido', { cuantos: di('casa.cosasRevisar', { n: rH.datos.filter((h) => h.nivel === 'revisar').length }) }) : di('casa.nada')}</li>{/each}</ul></div>
    <div><h2>{di('casa.casa')}</h2><ul>{#each r?.presencia ?? [] as p (p.equipo)}<li><Icono n={p.enCasa ? 'casa' : 'salir'} /><span class="crece">{p.nombre}</span><span class="tenue">{p.enCasa ? (piso(p.piso) ?? p.donde) : di('casa.fuera')}</span></li>{/each}</ul></div>
    {#if rAps.datos}<div><h2>{di('casa.wiFi2')}</h2><ul class="aps">{#each rAps.datos as a (a.nombre)}<li><span class="crece">{a.nombre}</span><Numero v={a.clientes} /></li>{/each}</ul></div>{/if}
    {#if b?.enLinea && b.avance != null && b.restanteS}<div><h2>{di('casa.imprimiendo')}</h2><p class="imp"><span class="crece">{b.tarea}</span><Numero v={b.avance} u="%" /></p><i class="raya"><b data-crece="x" style:transform="scaleX({b.avance / 100})"></b></i><p class="tenue">{di('casa.faltan', { restanteS: duracion(b.restanteS / 60) })}</p></div>{/if}
    <p class="tenue pie">{#if rC.datos}{di('casa.camarasViendo', { cuantos: num(rC.datos.filter((c) => c.estado === 'ok' && (vivo.estados.get(c.equipo) ?? 'ok') === 'ok').length /* el estado es por canal; el de vivo, del equipo entero (un DVR): vale el peor */), cuantos2: num(rC.datos.length) })}{/if}{r?.ultimaCaida ? di('casa.ultimoIncidente', { titulo: r.ultimaCaida.titulo.toLowerCase(), inicio: momento(r.ultimaCaida.inicio) }) : r ? di('casa.sinCaidas') : ''}{#if !vivo.conectado}<span class="t-aviso"> {di('casa.sinDatosVivo')}</span>{/if}</p>
  </section>
</main>

<style>
  .pared { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) minmax(0, 1fr); height: 100dvh; padding: clamp(1.4rem, 4vh, 4rem) clamp(1.4rem, 3.4vw, 5rem); font-size: 1.12rem; isolation: isolate; overflow: hidden; }
  .pared::before { content: ''; position: absolute; z-index: -1; inset: -6% 8%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.4; }
  .escena { position: absolute; inset: 3vh 27vw 3vh 20vw; pointer-events: none; }
  .izq, .lateral { position: relative; z-index: 1; }
  .izq { grid-column: 1; align-self: stretch; display: flex; flex-direction: column; } .dia { margin: 0; color: var(--t2); } .dia::first-letter { text-transform: uppercase; }
  .hora { display: flex; margin: 0; font: 200 clamp(4.6rem, 8.4vw, 13rem)/1 var(--titulos); letter-spacing: -0.03em; } .hora > span:not(.min) { color: var(--hondo); margin: 0 0.04em; } .min { display: flex; }
  .hora :global(.cifras), .hora :global(.hueco) { line-height: 1.2; }
  h1 { margin-top: clamp(1rem, 4vh, 3rem); max-width: 12ch; font-size: clamp(1.8rem, 2.7vw, 4rem); }
  .cifras { display: grid; grid-template-columns: repeat(2, auto); justify-content: start; gap: 1.2rem 3rem; margin: auto 0 0; } dt { font-size: 0.95rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 2.1rem; line-height: 1.2; } .mayor { grid-column: 1 / -1; } .mayor dd { font-size: 4.4rem; font-weight: 300; line-height: 1.1; }
  .lateral { grid-column: 3; align-self: end; display: grid; gap: 1.7rem; } h2 { margin-bottom: 0.3rem; padding-bottom: 0.45rem; border-bottom: 1px solid var(--filo-fuerte); font-size: 1.15rem; } li { display: flex; align-items: center; gap: 0.8rem; min-height: 2.7rem; border-bottom: 1px solid var(--filo); } li .tenue { font-size: 0.92rem; } .aps { display: grid; grid-template-columns: 1fr 1fr; column-gap: 1.6rem; } .imp { display: flex; gap: 1rem; align-items: baseline; margin: 0.5rem 0; font-size: 1.15rem; } .raya { display: block; height: 3px; background: var(--filo); overflow: hidden; margin-bottom: 0.5rem; } .raya b { display: block; height: 100%; background: var(--metal); transform-origin: left; } .pie { margin: 0; font-size: 0.92rem; } .peor { margin: 0.4rem 0; color: var(--caido); font-size: 0.98rem; } dd small { align-self: end; margin: 0 0 0.35rem 0.6rem; color: var(--t2); font-size: 0.85rem; white-space: nowrap; }
  @media (max-aspect-ratio: 11/10) { .pared { display: block; height: auto; min-height: 100dvh; } .escena { position: relative; inset: auto; height: 100vw; margin: 1.5rem 0; } .izq { display: block; } .cifras { margin-top: 1.5rem; grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr)); } .pared { display: flex; flex-direction: column; } .izq { order: 0; } .escena { order: 1; } .lateral { order: 2; } }
</style>
