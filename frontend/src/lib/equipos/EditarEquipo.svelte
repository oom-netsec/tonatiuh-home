<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { usarCatalogos } from '#lib/estado/lecturas';
  import { ui } from '#lib/estado/ui.svelte';
  import { tipo as nombreTipo } from '#lib/formato';
  import { nombreCampo } from '#lib/cambios';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import CamposFicha from './CamposFicha.svelte';
  import { enlace } from './ficha';
  import CamposRol from './CamposRol.svelte';
  import CamposVideo from './CamposVideo.svelte';
  import { armar, escribir, videoDe, type Video } from './flujos';
  import Icono from '#lib/componentes/Icono.svelte';

  let { equipo, alCerrar }: { equipo: E['Equipo']; alCerrar: () => void } = $props();
  const cat = usarCatalogos();
  type Renglon = { mac: string; modoIp: E['Interfaz']['modoIp']; ipEsperada: string };
  const renglones = (e: E['Equipo']): Renglon[] => e.interfaces.flatMap((i) => (i.mac ? [{ mac: i.mac, modoIp: i.modoIp, ipEsperada: i.ipEsperada ?? '' }] : []));
  let is = $state(untrack(() => renglones(equipo)));
  let isAntes = $state(untrack(() => JSON.stringify(renglones(equipo))));
  const MAC = /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/, IP = /^((25[0-5]|2[0-4]\d|1?\d?\d)(\.(?!$)|$)){4}$/;
  const MODOS = [['fija', di('equipos.fijaEquipo')], ['reserva', di('equipos.reservadaModem')], ['dhcp', 'DHCP'], ['ninguna', di('equipos.sinIp')]] as const;
  let video = $state<Video>(untrack(() => videoDe(equipo.flujos))), textoV = $state(untrack(() => escribir(equipo.flujos)));
  const textoVideo = (e: E['Equipo']) => `${videoDe(e.flujos)} ${escribir(e.flujos)}`;
  let vAntes = $state(untrack(() => textoVideo(equipo)));
  const limpia = (l: Renglon[]): Renglon[] => l.map((i) => ({ ...i, mac: i.mac.trim().toLowerCase(), ipEsperada: i.ipEsperada.trim() }));
  function revisar(l: Renglon[]): string {
    if (l.some((i) => !MAC.test(i.mac))) return di('equipos.cadaMacSonSeis');
    if (new Set(l.map((i) => i.mac)).size !== l.length) return di('equipos.hayMacRepetida');
    if (l.some((i) => i.ipEsperada && !IP.test(i.ipEsperada))) return di('equipos.esaIpEsperadaDireccion');
    return '';
  }
  const de = (e: E['Equipo']) => ({ nombre: e.nombre, tipo: e.tipo, icono: e.icono, modelo: e.modelo, dueno: e.dueno, notas: e.notas, vigilancia: { ...e.vigilancia }, rolRed: { ...e.rolRed } });
  const fichaDe = (e: E['Equipo']) => ({ serie: e.serie ?? '', softwareSO: e.softwareSO ?? '', softwareVersion: e.softwareVersion ?? '', compra: e.compra ?? '', garantia: e.garantia ?? '', etiquetas: [...(e.etiquetas ?? [])], documentos: (e.documentos ?? []).map((d) => ({ ...d })) });
  let ficha = $state(untrack(() => fichaDe(equipo)));
  let fichaAntes = untrack(() => fichaDe(equipo));
  let fAntes = untrack(() => de(equipo)); // contra esto se ve qué toqué: solo eso se manda (nombre y tipo siempre, los pide el contrato)
  let f = $state(untrack(() => de(equipo))), revision = $state(untrack(() => equipo.revision)), error = $state(''), ocupado = $state(false);
  let suyo = $state.raw<E['Equipo'] | null>(null), pinVideo = $state('');
  // 1.16: con la contraseña de video puesta, cambiar IP, MAC o flujo sin PIN la deja en «falta»
  const secretoPuesto = (e: E['Equipo']) => (e.flujos ?? []).some((x) => x.secreto === 'puesto');
  let conSecreto = $state(untrack(() => secretoPuesto(equipo)));
  const tocaVideo = $derived(conSecreto && (JSON.stringify(limpia($state.snapshot(is))) !== isAntes || `${video} ${textoV.trim()}` !== vAntes));
  const txt = (x: unknown) => JSON.stringify(x);
  /** Cada parte con su base, lo mío y lo guardado: lo que no toqué no es «mío». */
  type Parte = { k: string; nombre: string; base: unknown; mio: unknown; suyo: unknown };
  function partes(x: E['Equipo']): Parte[] {
    const fs = $state.snapshot(f) as Record<string, unknown>, fi = $state.snapshot(ficha) as Record<string, unknown>, ds = de(x) as Record<string, unknown>, fx = fichaDe(x) as Record<string, unknown>;
    return [
      ...Object.keys(fAntes).map((k) => ({ k, nombre: nombreCampo(k), base: (fAntes as Record<string, unknown>)[k], mio: fs[k], suyo: ds[k] })),
      ...Object.keys(fichaAntes).map((k) => ({ k, nombre: nombreCampo(k), base: (fichaAntes as Record<string, unknown>)[k], mio: fi[k], suyo: fx[k] })),
      { k: 'interfaces', nombre: nombreCampo('interfaces'), base: JSON.parse(isAntes), mio: limpia($state.snapshot(is)), suyo: renglones(x) },
      { k: 'flujos', nombre: nombreCampo('flujos'), base: vAntes, mio: `${video} ${textoV.trim()}`, suyo: textoVideo(x) },
    ];
  }
  const tocado = (p: Parte) => txt(p.mio) !== txt(p.base);
  // Se enseña lo que toqué y quedó distinto de lo guardado, y lo que cambió el otro sin que yo lo tocara.
  const distintos = $derived(suyo ? partes(suyo).filter((p) => (tocado(p) && txt(p.mio) !== txt(p.suyo)) || (!tocado(p) && txt(p.suyo) !== txt(p.base))) : []);
  /** Un valor de la tabla del choque: lo de adentro de vigilancia o del papel en la red, en palabras. */
  const valor = (x: unknown): string => Array.isArray(x) ? x.map(valor).join('; ') || '—' : (x && typeof x === 'object' ? Object.entries(x).filter(([, v]) => v != null && v !== false && v !== '').map(([k, v]) => (v === true ? nombreCampo(k) : `${nombreCampo(k)}: ${String(v)}`)).join(', ') : String(x ?? '')) || '—';

  async function guardar(ev: SubmitEvent) {
    ev.preventDefault();
    const l = limpia($state.snapshot(is)), cambiaron = JSON.stringify(l) !== isAntes;
    error = cambiaron ? revisar(l) : '';
    let flujos = null as E['Flujo'][] | null;
    const v = `${video} ${textoV.trim()}` !== vAntes ? armar(video, textoV) : null; // sin tocarlo no se manda
    if (typeof v === 'string') error = v; else flujos = v;
    // Solo lo que cambió: lo que no se manda se queda como está.
    const fi = $state.snapshot(ficha), tocada = Object.fromEntries(Object.entries(fi).filter(([k, x]) => JSON.stringify(x) !== JSON.stringify(fichaAntes[k as keyof typeof fichaAntes])));
    if (!error && 'documentos' in tocada && fi.documentos.some((d) => !d.titulo.trim() || !d.valor.trim() || (d.tipo === 'enlace' && !enlace(d.valor.trim())))) error = di('equipos.docMal');
    if (error) return;
    ocupado = true;
    try {
      await pedir(api.PATCH('/equipos/{equipo}', { params: { path: { equipo: equipo.id }, ...(tocaVideo && pinVideo ? { header: { 'X-Pin': pinVideo } } : {}) }, body: { revision, cambios: { ...Object.fromEntries(Object.entries($state.snapshot(f)).filter(([k, x]) => k === 'nombre' || k === 'tipo' || txt(x) !== txt(fAntes[k as keyof typeof fAntes]))) as { nombre: string; tipo: string }, ...tocada, ...(cambiaron ? { interfaces: l.map((i) => ({ mac: i.mac, modoIp: i.modoIp, ipEsperada: i.ipEsperada || null })) } : {}), ...(flujos ? { flujos } : {}) } } }));
      refrescar('inventario');
      ui.avisar(di('equipos.guardado2'));
      alCerrar();
    } catch (x) {
      if (x instanceof Falla && x.estado === 409) {
        try { suyo = await pedir(api.GET('/equipos/{equipo}', { params: { path: { equipo: equipo.id } } })); } catch (y) { ui.fallo(y); }
      } else error = x instanceof Falla ? x.message : di('equipos.algoFallo');
    } finally { ocupado = false; }
  }
  /** La base nueva es lo guardado: lo de antes ya no sirve para saber qué toqué. */
  function rebase(x: E['Equipo']) { fAntes = de(x); fichaAntes = fichaDe(x); isAntes = JSON.stringify(renglones(x)); vAntes = textoVideo(x); conSecreto = secretoPuesto(x); revision = x.revision; }
  function tomar() { if (suyo) { f = de(suyo); ficha = fichaDe(suyo); video = videoDe(suyo.flujos); textoV = escribir(suyo.flujos); is = renglones(suyo); rebase(suyo); suyo = null; } }
  /** Lo mío encima solo en lo que toqué; lo demás queda como el otro lo guardó (y nombre y tipo, que siempre se mandan, no le revierten nada). */
  function encima() {
    if (!suyo) return;
    const x = suyo, l = partes(x).filter((p) => !tocado(p)).map((p) => p.k), ds = de(x), fx = fichaDe(x);
    for (const k of l) {
      if (k in ds) (f as Record<string, unknown>)[k] = structuredClone((ds as Record<string, unknown>)[k]);
      else if (k in fx) (ficha as Record<string, unknown>)[k] = structuredClone((fx as Record<string, unknown>)[k]);
      else if (k === 'interfaces') is = renglones(x);
      else if (k === 'flujos') { video = videoDe(x.flujos); textoV = escribir(x.flujos); }
    }
    rebase(x); suyo = null;
  }
</script>

<Dialogo abierto titulo={di('equipos.editar', { nombre: equipo.nombre })} {alCerrar} ancho="46rem">
  {#if suyo}
    <p>{di('equipos.alguienGuardoMientrasEditabas')}</p>
    <table class="tabla"><thead><tr><th>{di('equipos.campo')}</th><th>{di('equipos.tuyo')}</th><th>{di('equipos.guardado')}</th></tr></thead><tbody>{#each distintos as p (p.k)}<tr><td>{p.nombre}</td><td>{tocado(p) ? valor(p.mio) : di('equipos.sinTocar')}</td><td>{valor(p.suyo)}</td></tr>{:else}<tr><td colspan="3" class="tenue">{di('equipos.datosSonIgualesCambio')}</td></tr>{/each}</tbody></table>
    <div class="pie-dialogo"><button class="boton" onclick={tomar}>{di('equipos.usarGuardado')}</button><button class="boton principal" onclick={encima}>{di('equipos.seguirMio')}</button></div>
  {:else}
    <form onsubmit={guardar}>
      <div class="campos">
        <label class="etiqueta">{di('equipos.nombre')} <input class="campo" bind:value={f.nombre} required maxlength="40" /></label>
        <label class="etiqueta">{di('equipos.tipo')} <select class="campo" bind:value={f.tipo}>{#each [...new Set([f.tipo, ...(cat.datos?.tipos ?? [])])] as t (t)}<option value={t}>{nombreTipo(t)}</option>{/each}</select></label>
        <label class="etiqueta">{di('equipos.modelo')} <input class="campo" bind:value={f.modelo} maxlength="60" /></label>
        <label class="etiqueta">{di('equipos.dueno')} <input class="campo" bind:value={f.dueno} maxlength="40" /></label>
        <label class="etiqueta">{di('equipos.vigila')} <select class="campo" bind:value={f.vigilancia.tipo}><option value="ping">{di('equipos.ping')}</option><option value="tcp">{di('equipos.puertoTcp')}</option><option value="fuente">{di('equipos.propiaFuente')}</option><option value="ninguna">{di('equipos.vigila2')}</option></select></label>
        {#if f.vigilancia.tipo === 'tcp'}<label class="etiqueta">{di('equipos.puerto')} <input class="campo" type="number" min="1" max="65535" bind:value={f.vigilancia.puerto} required /></label>{/if}
        <CamposVideo bind:video bind:texto={textoV} original={videoDe(equipo.flujos)} />
        <CamposRol bind:rol={f.rolRed} />
        <label class="etiqueta ancho">{di('equipos.notas')} <textarea class="campo" rows="2" bind:value={f.notas}></textarea></label>
      </div>
      <div class="casillas">
        <label class="casilla"><input type="checkbox" bind:checked={f.vigilancia.seApagaAProposito} /> {di('equipos.apagaProposito')}</label>
        <label class="casilla"><input type="checkbox" bind:checked={f.vigilancia.calidad} /> {di('equipos.medirLatenciaPerdida')}</label>
        <label class="casilla"><input type="checkbox" bind:checked={f.rolRed.presencia} /> {di('equipos.cuentaPresencia')}</label>
        <label class="casilla"><input type="checkbox" bind:checked={f.rolRed.puntoFijo} /> {di('equipos.puntoFijoCalibrarDistancia')}</label>
        <label class="casilla"><input type="checkbox" bind:checked={f.rolRed.emisorSyslog} /> {di('equipos.mandaSyslog')}</label>
      </div>
      <CamposFicha bind:f={ficha} />
      <fieldset>
        <legend>{di('equipos.interfaces')}</legend>
        {#each is as i, k (k)}
          <div class="interfaz">
            <label class="etiqueta">{di('equipos.mac')} <input class="campo mono" bind:value={i.mac} spellcheck="false" autocapitalize="none" placeholder="00:00:5e:00:53:…" /></label>
            <label class="etiqueta">{di('equipos.modoIp')} <select class="campo" bind:value={i.modoIp}>{#each MODOS as [v, t] (v)}<option value={v}>{t}</option>{/each}</select></label>
            <label class="etiqueta">{di('equipos.ipEsperada')} <input class="campo mono" bind:value={i.ipEsperada} inputmode="decimal" placeholder={di('equipos.cualquiera')} /></label>
            <button type="button" class="boton icono plano" aria-label={di('equipos.quitarInterfaz', { mac: i.mac || di('equipos.nueva') })} onclick={() => is.splice(k, 1)}><Icono n="basura" t={18} /></button>
          </div>
        {/each}
        <button type="button" class="boton chico" onclick={() => is.push({ mac: '', modoIp: 'dhcp', ipEsperada: '' })}><Icono n="mas" t={16} /> {di('equipos.agregarInterfaz')}</button>
        <p class="nota">{di('equipos.macIdentidadEquipoCambiar')}</p>
      </fieldset>
      <p class="etiqueta">{di('equipos.icono')}</p>
      <div class="fila iconos">{#each cat.datos?.iconos ?? [] as i (i)}<button type="button" class="boton icono chico" aria-label={nombreTipo(i)} aria-pressed={f.icono === i} onclick={() => (f.icono = i)}><Icono n={i} /></button>{/each}</div>
      {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
      {#if tocaVideo}<p class="apunte" id="aviso-video"><Icono n="aviso" t={16} /> {di('equipos.videoPasaAFalta')}</p><label class="etiqueta">{di('equipos.pinConserva')} <input class="campo" type="password" inputmode="numeric" autocomplete="off" aria-describedby="aviso-video" bind:value={pinVideo} /></label>{/if}
      <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('equipos.cancelar')}</button><button class="boton principal" disabled={ocupado || !f.nombre.trim()}>{di('equipos.guardar')}</button></div>
    </form>
  {/if}
</Dialogo>

<style>
  .campos { display: grid; grid-template-columns: 1fr 1fr; gap: 1rem 1.4rem; } .ancho { grid-column: 1 / -1; } .casillas { display: grid; grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr)); margin: 0.8rem 0; } .iconos { gap: 0.35rem; margin-top: -0.5rem; }
  fieldset { margin: 0.6rem 0 1.2rem; padding: 1rem 0 0; border: 0; border-top: 1px solid var(--filo); } legend { float: left; width: 100%; font: 500 1.02rem var(--titulos); margin-bottom: 0.8rem; } .interfaz { clear: both; display: grid; grid-template-columns: 1.3fr 1.2fr 1fr auto; align-items: end; gap: 0.8rem; margin-bottom: 0.8rem; } .nota { margin: 0.7rem 0 0; font-size: 0.82rem; color: var(--t3); }
  @media (max-width: 560px) { .interfaz { grid-template-columns: 1fr auto; } .interfaz label { grid-column: 1; } .interfaz button { grid-column: 2; grid-row: 1; } .campos { grid-template-columns: minmax(0, 1fr); } }
</style>
