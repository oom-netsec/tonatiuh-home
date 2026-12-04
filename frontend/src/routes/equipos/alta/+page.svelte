<script lang="ts">
  // Alta guiada: qué es → cómo se llama → dónde está → cómo se vigila → revisar. Se puede volver atrás sin perder nada.
  import { di } from '#lib/idioma/idioma.svelte';
  import { goto } from '$app/navigation';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { usarCatalogos, usarEquipos, usarPorAprobar, usarSwitch } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace, ipUtil, tipo as nombreTipo } from '#lib/formato';
  import { PISOS } from '#lib/casa/iso';
  import Icono from '#lib/componentes/Icono.svelte';
  import CamposRol from '#lib/equipos/CamposRol.svelte';
  import CamposVideo from '#lib/equipos/CamposVideo.svelte';
  import { armar, mal, type Camara, type Video } from '#lib/equipos/flujos';
  import CamarasRed from '#lib/equipos/CamarasRed.svelte';
  import ProbarCamara from '#lib/equipos/ProbarCamara.svelte';
  import SelectorLugar from '#lib/equipos/SelectorLugar.svelte';

  const pa = usarPorAprobar(), cat = usarCatalogos();
  const PASOS = [di('equipos.aparecio'), di('equipos.quien'), di('equipos.dondeEsta2'), di('equipos.comoVigila'), di('equipos.revisar')];
  let paso = $state(0), mac = $state(page.url.searchParams.get('mac') ?? ''), error = $state(''), ocupado = $state(false);
  let f = $state({ nombre: '', tipo: '', icono: '', modelo: '', dueno: '', notas: '' });
  let lugar = $state.raw<E['Lugar'] | null>(null);
  let vig = $state<E['Vigilancia']>({ tipo: 'ping', puerto: null, calidad: false, seApagaAProposito: false });
  let rol = $state<E['RolRed']>({ emisorSyslog: false, presencia: false, puntoFijo: false, ap: null, regla: null });
  let video = $state<Video>(''), textoV = $state(''), puerto = $state('');
  let cam = $state<Camara>({ puerto: '', ruta: '', perfil: '' }), ipCam = $state(''); // ONVIF o RTSP (contrato 1.13)
  const flujos = $derived(armar(video, textoV, cam)), esIp = $derived(video === 'onvif' || video === 'rtsp');
  const sw = usarSwitch(), eq = usarEquipos();
  /** Sin enlace y sin nadie detrás */
  const libres = $derived((sw.datos?.puertos ?? []).filter((p) => p.estado !== 'arriba' && !p.macs.length));
  const elSwitch = $derived(eq.datos?.find((e) => e.tipo === 'switch'));
  const m = $derived(mac.trim().toLowerCase()), macBien = $derived(!m || /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(m));
  const visto = $derived(pa.datos?.find((x) => x.mac === m));
  const listo = $derived([macBien, !!f.nombre.trim() && !!f.tipo && typeof flujos !== 'string', true, vig.tipo !== 'tcp' || !!vig.puerto, true]);
  let caja = $state<HTMLElement>();
  function ir(n: number) { paso = n; caja?.focus(); }
  /** Una cámara que contestó en la red: lo que dijo llena el alta. */
  function usarCamara(c: E['CamaraDescubierta']) { mac = c.mac ?? ''; f.nombre = c.nombre ?? ''; f.tipo = f.icono = 'camara'; f.modelo = c.hardware ?? ''; video = 'onvif'; cam = { puerto: String(c.puerto), ruta: '', perfil: '' }; ipCam = c.ip; }
  async function crear() {
    ocupado = true;
    error = '';
    try {
      const e = await pedir(api.POST('/equipos', { body: { nombre: f.nombre.trim(), tipo: f.tipo, icono: f.icono || f.tipo, modelo: f.modelo, dueno: f.dueno, notas: f.notas, macs: m ? [m] : [], lugar, vigilancia: vig, rolRed: { ...$state.snapshot(rol), puntoFijo: !!lugar }, ...(video ? { flujos: flujos as E['Flujo'][] } : {}) } }));
      // el equipo ya quedó: si el enlace falla se dice, pero no se pierde el alta
      if (puerto && elSwitch) await ui.intentar(() => pedir(api.POST('/red/enlaces', { body: { a: { equipo: e.id, puerto: null }, b: { equipo: elSwitch.id, puerto }, tipo: 'cable' } })));
      refrescar('inventario');
      ui.avisar(di('equipos.estaInventario', { nombre: e.nombre }));
      void goto(`/equipos/${e.id}`);
    } catch (x) { error = x instanceof Falla ? x.message : di('equipos.algoFallo'); } finally { ocupado = false; }
  }
</script>

<div class="alta">
  <header><a class="enlace" href="/equipos">{di('equipos.equipos')}</a><h1><Letras texto={di('equipos.darAlta')} /></h1></header>
  {#if !sesion.puede('crearEquipo')}<p class="vacio">{di('equipos.tuCuentaVeTodo')}</p>{:else}
    <ol class="pasos">{#each PASOS as p, i (p)}<li><button aria-current={paso === i ? 'step' : undefined} disabled={i > paso && !listo.slice(0, i).every(Boolean)} onclick={() => ir(i)}>{p}</button></li>{/each}</ol>
    <div class="cuerpo" bind:this={caja} tabindex="-1">
      {#key paso}<div class="llega">
        {#if paso === 0}
          <h2>{di('equipos.cualEstos')}</h2>
          <div class="opciones">
            {#each pa.datos ?? [] as x (x.mac)}<button class="op" aria-pressed={m === x.mac} onclick={() => (mac = x.mac)}><b>{x.fabricante || di('equipos.fabricanteDesconocido')}</b><span class="mono">{x.mac}</span><span class="tenue">{x.donde}{ipUtil(x.ip) ? `, ${x.ip}` : ''}, {hace(x.ultima)}</span>{#if x.macPrivada}<span class="t-aviso">{di('equipos.macPrivadaPuedeCambiar')}</span>{/if}</button>{:else}<p class="tenue">{di('equipos.hayEquiposNuevosRed')}</p>{/each}
          </div>
          <CamarasRed alUsar={usarCamara} />
          <label class="etiqueta mac">{di('equipos.escribeMac')} <input class="campo mono" bind:value={mac} placeholder="00:00:5e:00:53:…" spellcheck="false" /></label>
          {#if !macBien}<p class="error-campo">{di('equipos.sonSeisParesSeparados')}</p>{/if}
        {:else if paso === 1}
          <h2>{di('equipos.comoLlama')}</h2>
          <div class="campos">
            <label class="etiqueta">{di('equipos.nombre')} <input class="campo" bind:value={f.nombre} maxlength="40" required /></label>
            <label class="etiqueta">{di('equipos.tipo')} <select class="campo" bind:value={f.tipo} onchange={() => (f.icono = f.tipo)}><option value="" disabled>{di('equipos.elige')}</option>{#each cat.datos?.tipos ?? [] as t (t)}<option value={t}>{nombreTipo(t)}</option>{/each}</select></label>
            <label class="etiqueta">{di('equipos.modelo')} <input class="campo" bind:value={f.modelo} maxlength="60" /></label>
            <label class="etiqueta">{di('equipos.dueno')} <input class="campo" bind:value={f.dueno} maxlength="40" /></label>
            <CamposVideo bind:video bind:texto={textoV} bind:cam />
            <label class="etiqueta ancho">{di('equipos.notas')} <textarea class="campo" rows="3" bind:value={f.notas}></textarea></label>
          </div>
          {#if video === 'dahua' && textoV.trim() && typeof flujos === 'string'}<p class="error-campo" role="alert">{mal()}</p>{/if}
          {#if esIp && (cam.ruta || cam.puerto) && typeof flujos === 'string'}<p class="error-campo" role="alert">{flujos}</p>{/if}
          {#if esIp}{@const ipVista = ipUtil(visto?.ip) ?? ''}<ProbarCamara tipo={video as 'onvif' | 'rtsp'} bind:cam bind:ip={() => ipCam || ipVista, (v) => (ipCam = v)} />{/if}
          <p class="etiqueta">{di('equipos.icono')}</p>
          <div class="fila iconos">{#each cat.datos?.iconos ?? [] as i (i)}<button class="boton icono" aria-label={nombreTipo(i)} aria-pressed={f.icono === i} onclick={() => (f.icono = i)}><Icono n={i} t={22} /></button>{/each}</div>
        {:else if paso === 2}
          <h2>{di('equipos.dondeEsta')}</h2>
          <p class="tenue">{di('equipos.tocaPlanoMueveCasa')}</p>
          <label class="etiqueta mac">{di('equipos.puertoSwitch')} <select class="campo" bind:value={puerto}><option value="">{di('equipos.sinElegir')}</option>{#each libres as p (p.puerto)}<option value={p.puerto}>{p.puerto}{p.descripcion ? `, ${p.descripcion}` : ''}{p.estado === 'apagado' ? di('equipos.apagadoPar') : ''}</option>{/each}</select><span>{di('equipos.libresAhoraSoloDibuja')}</span></label>
          <SelectorLugar bind:lugar nombre={f.nombre || di('equipos.equipo')} />
        {:else if paso === 3}
          <h2>{di('equipos.comoSabeEstaBien')}</h2>
          <div class="opciones chicas">
            {#each [['ping', di('equipos.ping'), di('equipos.contestaRed')], ['tcp', di('equipos.puertoTcp'), di('equipos.servicioContesta')], ['fuente', di('equipos.propiaFuente'), di('equipos.diceRecolector')], ['ninguna', di('equipos.vigila2'), di('equipos.soloApareceInventario')]] as [k, t, d] (k)}<button class="op" aria-pressed={vig.tipo === k} onclick={() => (vig.tipo = k as typeof vig.tipo)}><b>{t}</b><span class="tenue">{d}</span></button>{/each}
          </div>
          {#if vig.tipo === 'tcp'}<label class="etiqueta mac">{di('equipos.puerto')} <input class="campo" type="number" min="1" max="65535" bind:value={vig.puerto} /></label>{/if}
          <label class="casilla"><input type="checkbox" bind:checked={vig.seApagaAProposito} /> {di('equipos.apagaPropositoContestaFalla')}</label>
          <label class="casilla"><input type="checkbox" bind:checked={vig.calidad} /> {di('equipos.medirTambienLatenciaPerdida')}</label>
          <label class="casilla"><input type="checkbox" bind:checked={rol.presencia} /> {di('equipos.cargaPersonaSirveSaber')}</label>
          <label class="casilla"><input type="checkbox" bind:checked={rol.emisorSyslog} /> {di('equipos.mandaSyslog')}</label>
          <div class="campos"><CamposRol bind:rol /></div>
        {:else}
          <h2>{f.nombre}</h2>
          <dl class="revisa">
            <div><dt>{di('equipos.tipo')}</dt><dd class="fila"><Icono n={f.icono || f.tipo} /> {nombreTipo(f.tipo)}</dd></div>
            <div><dt>{di('equipos.mac')}</dt><dd class="mono">{m || di('equipos.sinMacTodavia')}</dd></div>
            {#if visto}<div><dt>{di('equipos.visto2')}</dt><dd>{visto.donde}{ipUtil(visto.ip) ? `, ${visto.ip}` : ''}</dd></div>{/if}
            <div><dt>{di('equipos.modeloDueno')}</dt><dd>{[f.modelo, f.dueno].filter(Boolean).join(', ') || '—'}</dd></div>
            {#if video}<div><dt>{di('equipos.video')}</dt><dd>{di('equipos.contrasenaPoneDespuesExpediente', { video: video === 'tapo' ? di('equipos.camaraTapo') : video === 'onvif' ? di('equipos.camaraOnvif') : video === 'rtsp' ? di('equipos.camaraRtsp') : di('equipos.grabadorDahuaCanales', { textoV }) })}</dd></div>{/if}
            {#if puerto}<div><dt>{di('equipos.puerto')}</dt><dd>{puerto}</dd></div>{/if}
            {#if rol.ap || rol.regla}<div><dt>{di('equipos.papel')}</dt><dd>{[rol.ap && di('equipos.puntoAcceso2', { ap: rol.ap }), rol.regla && di('equipos.regla', { regla: rol.regla })].filter(Boolean).join(', ')}</dd></div>{/if}
            <div><dt>{di('equipos.lugar')}</dt><dd>{lugar ? di('equipos.lugarCm', { piso: PISOS.find((p) => p.id === lugar?.piso)?.titulo, x: lugar.x, y: lugar.y }) : di('equipos.sinLugarFijo2')}</dd></div>
            <div><dt>{di('equipos.vigilancia2')}</dt><dd>{vig.tipo === 'ninguna' ? di('comun.ninguna') : vig.tipo === 'tcp' ? di('equipos.puertoN', { puerto: vig.puerto }) : vig.tipo === 'ping' ? di('equipos.ping') : di('equipos.propiaFuente')}{vig.seApagaAProposito ? di('equipos.apagaProposito2') : ''}</dd></div>
          </dl>
          {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
        {/if}
      </div>{/key}
    </div>
    <div class="pie">
      <button class="boton plano" disabled={paso === 0} onclick={() => ir(paso - 1)}><Icono n="atras" t={18} /> {di('equipos.atras')}</button>
      {#if paso < 4}<button class="boton principal" disabled={!listo[paso]} onclick={() => ir(paso + 1)}>{paso === 0 && !m ? di('equipos.seguirSinMac') : di('equipos.seguir')}</button>{:else}<button class="boton principal" disabled={ocupado} onclick={crear}>{ocupado ? di('equipos.dandoAlta') : di('equipos.darAlta')}</button>{/if}
    </div>
  {/if}
</div>

<style>
  .alta { max-width: 68rem; margin: 0 auto; padding-top: clamp(1.6rem, 4vh, 3rem); } header { display: grid; gap: 0.5rem; justify-items: start; }
  .pasos { display: grid; grid-template-columns: repeat(5, 1fr); gap: 0.5rem; margin: 2rem 0 2.4rem; }
  .pasos button { width: 100%; min-height: 3rem; padding: 0; border: 0; border-top: 1px solid var(--filo-fuerte); background: none; text-align: left; color: var(--t3); cursor: pointer; font-size: 0.88rem; } .pasos button:disabled { cursor: default; }
  .pasos button[aria-current] { border-top-color: var(--metal); color: var(--luz); box-shadow: 0 -1px 0 var(--metal); }
  .cuerpo { min-height: 22rem; outline: none; } h2 { font-size: 1.7rem; margin-bottom: 1.3rem; font-weight: 300; }
  .opciones { display: grid; grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr)); gap: 0.9rem; margin-bottom: 1.6rem; } .chicas { grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr)); }
  .op { display: grid; gap: 0.25rem; padding: 1.1rem 1.2rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: var(--fondo-1); text-align: left; cursor: pointer; font-size: 0.9rem; } .op b { font: 400 1.1rem var(--titulos); } .op:hover { border-color: var(--hondo); } .op[aria-pressed='true'] { border-color: var(--metal); background: #15130e; }
  .mac { max-width: 24rem; } .campos { display: grid; grid-template-columns: repeat(2, 1fr); gap: 1.1rem 1.6rem; margin-bottom: 1.4rem; } .ancho { grid-column: 1 / -1; } .iconos { gap: 0.4rem; }
  .revisa div { display: grid; grid-template-columns: 11rem 1fr; padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); } dd { margin: 0; }
  .pie { display: flex; justify-content: space-between; margin-top: 2rem; padding-top: 1.4rem; border-top: 1px solid var(--filo); }
  @media (max-width: 620px) { .pasos { grid-template-columns: repeat(5, 1fr); } .pasos button { font-size: 0; min-height: 1.5rem; } .pasos button[aria-current] { font-size: 0.85rem; white-space: nowrap; } .campos { grid-template-columns: minmax(0, 1fr); } .revisa div { grid-template-columns: 7rem 1fr; } }
</style>
