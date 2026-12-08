<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { usarDiagrama, usarEquipos, usarResumen } from '#lib/estado/lecturas';
  import { usar } from '#lib/estado/recurso.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import type { E } from '#lib/api/cliente';
  import { bps, duracion, hace, momento, tasa, tipo } from '#lib/formato';
  import { goto } from '$app/navigation';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { rutaPanel, tocaAbrir, usarPaneles } from '#lib/estado/paneles';
  import Tira from '#lib/paneles/Tira.svelte';
  import Casa from '#lib/casa/Casa.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Ip from '#lib/componentes/Ip.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { macFicha } from '#lib/red/fichaWifi';
  import Numero from '#lib/componentes/Numero.svelte';
  import EnTuRed from '#lib/equipos/EnTuRed.svelte';

  const rP = usarPaneles();
  // El que la persona marcó, una vez al entrar.
  $effect(() => { const a = rP.datos?.abre, u = sesion.datos?.usuario; if (!rP.datos || !u || !tocaAbrir(u)) return; if (a && rP.datos.paneles.some((p) => p.id === a)) void goto(rutaPanel(a), { replaceState: true }); });
  const rEquipos = usarEquipos(), rDiagrama = usarDiagrama(), rResumen = usarResumen();
  const rWifi = usar('clientes', () => pedir(api.GET('/red/wifi/clientes')), 'wifi'); // la MAC de la ficha, con la misma regla que Equipos
  const r = $derived(vivo.resumen ?? rResumen.datos);
  const net = $derived(vivo.internet ?? r?.internet ?? null);
  const equipos = $derived(rEquipos.datos ?? []);
  const estadoDe = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado;
  const malos = $derived(equipos.filter((e) => e.etapa === 'en_uso' && ['caido', 'aviso'].includes(estadoDe(e))).sort((a, b) => (estadoDe(a) === 'caido' ? 0 : 1) - (estadoDe(b) === 'caido' ? 0 : 1)));
  const enLinea = $derived(r?.equipos.filter((e) => e.estado === 'ok').length ?? null);
  const frase = $derived(!r ? di('casa.casa2') : net?.enLinea === false ? di('casa.sinInternet') : r.problemas ? di('casa.equiposPidenAtencion', { n: r.problemas }) : r.estado === 'ok' ? di('casa.todoOrden') : di('casa.hayCosasRevisar'));
  const baja = $derived(tasa(net?.consumoBajadaBps)), sube = $derived(tasa(net?.consumoSubidaBps));

  let piso = $state<string | null>(null), elegido = $state<string | null>(null);
  const sel = $derived(equipos.find((e) => e.id === elegido));
  const macSel = $derived(sel ? macFicha(sel, rWifi.datos ?? []) : null);
  const traficoSel = $derived.by(() => { const l = rDiagrama.datos?.enlaces.find((x) => x.a.equipo === elegido || (x.b.equipo === elegido && x.b.puerto)); return l ? r?.trafico.find((t) => t.enlace === l.id) : undefined; });
</script>

<!-- Inventario vacío (instalación nueva): la portada es lo que se ve en la red. -->
{#if rEquipos.datos?.length === 0}
<EnTuRed />
{:else}
<Tira />
<section class="portada" class:con-tira={!!rP.datos?.paneles.length} aria-label={di('casa.casa2')}>
  <div class="escena"><Casa {equipos} enlaces={rDiagrama.datos?.enlaces} trafico={r?.trafico} {estadoDe} bind:piso bind:elegido /></div>

  <div class="dicho" class:aparte={piso}>
    <h1><Letras texto={frase} /></h1>
    <p class="tenue">{#if r}{di('casa.linea', { enLinea, cuantos: r.equipos.length, porRevisar: di('casa.cosasRevisar', { n: r.porRevisar }) })}{:else if rResumen.error}{rResumen.error.message}. <button class="enlace" onclick={rResumen.cargar}>{di('casa.reintentar')}</button>{:else}{di('casa.leyendo')}{/if}</p>
    <div class="cifra-mayor">
      <span class="pie">{di('casa.bajandoAhora')}</span>
      <Numero v={baja.v} d={baja.d} u={baja.u} metal />
    </div>
    <dl class="cifras">
      <div><dt>{di('casa.subiendo')}</dt><dd><Numero v={sube.v} d={sube.d} u={sube.u} /></dd></div>
      <div><dt>{di('casa.latencia')}</dt><dd><Numero v={net?.latenciaMs} u="ms" /></dd></div>
      <div><dt>{di('casa.wiFi')}</dt><dd><Numero v={r?.clientes} /></dd></div>
      <div><dt>{di('casa.nuevosHoy')}</dt><dd><Numero v={r?.desconocidosHoy} /></dd></div>
    </dl>
  </div>

  <aside class="lado">
    {#if sel}
      <div class="ficha-sel llega">
        <div class="fila entre"><h2>{sel.nombre}</h2><button class="boton plano icono chico" aria-label={di('casa.cerrarFicha')} onclick={() => (elegido = null)}><Icono n="cerrar" t={18} /></button></div>
        <hr class="horizonte" />
        <dl class="datos">
          <div><dt>{tipo(sel.tipo)}</dt><dd><Estado e={estadoDe(sel)} /></dd></div>
          <div><dt>{di('casa.direccion')}</dt><dd><Ip interfaces={sel.interfaces} /></dd></div>
          <div><dt>{di('casa.conectado')}</dt><dd>{sel.interfaces[0]?.donde ?? di('casa.sinDato')}</dd></div>
          {#if traficoSel}<div><dt>{di('casa.trafico')}</dt><dd class="nums">{bps(traficoSel.entradaBps)} / {bps(traficoSel.salidaBps)}</dd></div>{/if}
          <div><dt>{di('casa.visto')}</dt><dd>{hace(sel.interfaces[0]?.vista)}</dd></div>
        </dl>
        <a class="boton principal" href="/equipos/{sel.id}">{di('casa.abrirExpediente')}</a>
        {#if macSel}<button class="boton" onclick={() => (ui.fichaWifi = { mac: macSel!, nombre: sel.nombre })}><Icono n="ap" t={18} /> {di('comun.fichaWifi')}</button>{/if}
      </div>
    {:else}
      <div class="grupo">
        <h2>{di('casa.atender')}</h2>
        <ul>
          {#each malos.slice(0, 4) as e (e.id)}
            <li><button class="renglon" onclick={() => (elegido = e.id)}><Estado e={estadoDe(e)} texto={false} /><span class="crece">{e.nombre}</span><span class="tenue">{hace(vivo.desdeDe(e)).replace('hace ', '')}</span></button></li>
          {:else}<li class="tenue renglon">{di('casa.nadaPideAtencion')}</li>{/each}
        </ul>
      </div>
      <div class="grupo">
        <h2>{di('casa.casa')}</h2>
        <ul>
          {#each r?.presencia ?? [] as p (p.equipo)}
            <li class="renglon"><Icono n={p.enCasa ? 'casa' : 'salir'} t={16} /><span class="crece">{p.nombre}</span><span class="tenue">{p.enCasa ? p.donde : p.vista ? di('casa.fueraDesde', { duracion: duracion((Date.now() - new Date(p.vista).getTime()) / 60000) }) : di('casa.fueraNuncaVisto')}</span></li>
          {:else}<li class="tenue renglon">{di('casa.sinPresenciaMostrar')}</li>{/each}
        </ul>
      </div>
      {#if r?.ultimaCaida}
        <div class="grupo">
          <h2>{di('casa.ultimoIncidente2')}</h2>
          <a class="renglon" href="/operacion/incidentes"><Icono n="reloj" t={16} /><span class="crece dos-l" title={r.ultimaCaida.titulo}>{r.ultimaCaida.titulo}</span><span class="tenue">{momento(r.ultimaCaida.inicio)}</span></a>
        </div>
      {/if}
    {/if}
  </aside>
</section>

{/if}
<style>
  .portada { position: relative; display: grid; grid-template-columns: minmax(min(19rem, 26vw), 1fr) minmax(0, 2.3fr) minmax(17rem, 1fr); min-height: calc(100dvh - 4.5rem - 2rem); margin-bottom: -4rem; isolation: isolate; }
  .portada::before { content: ''; position: absolute; z-index: -1; left: 50%; top: 46%; width: 96%; height: 108%; translate: -50% -50%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.34; pointer-events: none; }
  .dicho { position: relative; z-index: 1; grid-column: 1; grid-row: 1; align-self: start; padding-top: clamp(2rem, 7vh, 5.5rem); pointer-events: none; transition: opacity 500ms var(--peso); }
  .con-tira { min-height: calc(100dvh - 4.5rem - 2rem - 2.75rem); }
  .aparte { opacity: 0; }
  .dicho .enlace { pointer-events: auto; }
  .dicho h1 { max-width: 11ch; margin-bottom: 0.9rem; }
  .cifra-mayor { margin-top: clamp(1.6rem, 6vh, 4.5rem); display: grid; }
  .cifra-mayor .pie, dt { color: var(--t2); font-size: 0.85rem; }
  .cifra-mayor :global(.numero) { font-size: clamp(3.6rem, 5.4vw, 7rem); font-weight: 300; letter-spacing: -0.03em; }
  .cifra-mayor :global(.unidad) { font-size: 1.1rem; }
  .cifras { display: grid; grid-template-columns: repeat(2, auto); justify-content: start; gap: 1.1rem 2.6rem; margin: clamp(1rem, 3vh, 2rem) 0 0; }
  dd { margin: 0; } .cifras dd { font-size: 1.65rem; line-height: 1.2; font-weight: 400; }
  .escena { grid-column: 1 / -1; grid-row: 1; position: relative; min-height: 0; padding: 1rem 0; margin: 0 clamp(17rem, 21.6vw, 26rem) 0 clamp(13rem, 17vw, 24rem); }
  .lado { grid-column: 3; grid-row: 1; align-self: end; justify-self: end; width: 100%; max-width: 26rem; display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.9rem; padding-bottom: 2rem; z-index: 2; }
  .grupo h2, .ficha-sel h2 { font-size: 1.02rem; font-weight: 500; }
  .grupo h2 { margin-bottom: 0.35rem; padding-bottom: 0.5rem; border-bottom: 1px solid var(--filo-fuerte); }
  .renglon { display: flex; align-items: center; gap: 0.75rem; width: 100%; min-height: 2.6rem; border: 0; border-bottom: 1px solid var(--filo); background: none; padding: 0; text-align: left; text-decoration: none; font-size: 0.9rem; }
  button.renglon, a.renglon { cursor: pointer; } button.renglon:hover, a.renglon:hover { color: var(--luz); border-color: var(--hondo); }
  .renglon .tenue { font-size: 0.82rem; white-space: nowrap; }
  .renglon .crece { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .renglon .dos-l { white-space: normal; text-wrap: pretty; line-height: 1.35; padding: 0.5rem 0; }
  .ficha-sel { display: grid; gap: 0.9rem; padding: 1.4rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); background: #0b0b0e; }
  .datos { display: grid; margin: 0; } .datos div { display: flex; justify-content: space-between; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; }

  @media (max-width: 1080px) {
    .portada { grid-template-columns: 1fr 1fr; grid-template-rows: auto auto auto; gap: 0 2rem; margin-bottom: 0; }
    .portada::before { top: 40%; }
    .dicho { grid-column: 1 / -1; display: grid; grid-template-columns: auto 1fr; gap: 0 3rem; align-items: end; padding-top: 2rem; }
    .dicho h1, .dicho > p { grid-column: 1; } .dicho h1 { max-width: none; } .dicho > p { margin: 0; align-self: start; }
    .cifra-mayor { grid-column: 2; grid-row: 1 / 3; justify-self: end; margin: 0; text-align: right; justify-items: end; }
    .cifra-mayor :global(.numero) { font-size: 4.4rem; }
    .cifras { grid-column: 1 / -1; grid-template-columns: repeat(4, auto); justify-content: space-between; width: 100%; padding: 1rem 0; margin: 1rem 0 0; border-top: 1px solid var(--filo); }
    .aparte { opacity: 1; }
    .escena { grid-row: 2; margin: 0; height: min(58rem, 112vw, max(34rem, 100dvh - 22.5rem)); padding: 0; }
    .lado { grid-column: 1 / -1; grid-row: 3; max-width: none; grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr)); gap: 1.4rem 2.2rem; padding: 1.5rem 0; align-items: start; }
  }
  @media (max-width: 1080px) and (orientation: landscape) { .escena { height: 78vh; } }
  @media (max-width: 620px) {
    .dicho { display: block; padding-top: 1.5rem; }
    .cifra-mayor { margin-top: 1.1rem; justify-self: start; justify-items: start; text-align: left; } .cifra-mayor :global(.numero) { font-size: 3.6rem; }
    .cifras { grid-template-columns: repeat(2, 1fr); gap: 0.9rem; } .cifras dd { font-size: 1.45rem; }
    .escena { height: 116vw; margin: 0 calc(var(--margen) * -0.6); }
  }
</style>
