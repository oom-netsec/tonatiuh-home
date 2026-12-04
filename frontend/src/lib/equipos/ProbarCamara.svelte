<script lang="ts">
  // Probar una cámara ONVIF o RTSP antes del alta (contrato 1.13). La contraseña solo viaja en la prueba: se borra al terminar y nunca se muestra de vuelta.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import Icono from '#lib/componentes/Icono.svelte';
  import type { Camara } from './flujos';
  let { tipo, cam = $bindable(), ip = $bindable() }: { tipo: 'onvif' | 'rtsp'; cam: Camara; ip: string } = $props();
  let usuario = $state(''), contrasena = $state(''), probando = $state(false), res = $state.raw<E['ResultadoPrueba'] | null>(null), error = $state('');
  async function probar(ev: SubmitEvent) {
    ev.preventDefault();
    probando = true; error = ''; res = null;
    const clave = contrasena;
    contrasena = ''; // no se queda en la pantalla, salga como salga
    try {
      res = await pedir(api.POST('/camaras/probar', { body: { ip: ip.trim(), tipo, puerto: cam.puerto.trim() ? Number(cam.puerto) : null, ruta: tipo === 'rtsp' ? cam.ruta || null : null, perfil: tipo === 'onvif' ? cam.perfil || null : null, usuario, contrasena: clave } }));
    } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { probando = false; }
  }
  const quien = $derived(res ? [[res.fabricante, res.modelo].filter(Boolean).join(' '), res.version].filter(Boolean).join(', ') : '');
  const medida = (p: E['ResultadoPrueba']['perfiles'][number]) => [p.nombre, p.ancho && p.alto ? `${p.ancho} × ${p.alto}` : null, p.codec].filter(Boolean).join(', ');
</script>

<fieldset class="prueba">
  <legend>{di('equipos.probarAntes')}</legend>
  <p class="tenue">{di('equipos.probarNota')}</p>
  <form class="campos" onsubmit={probar}>
    <label class="etiqueta">{di('equipos.ipCamara')} <input class="campo mono" bind:value={ip} inputmode="decimal" spellcheck="false" autocomplete="off" required /></label>
    <label class="etiqueta">{di('equipos.usuarioCamara')} <input class="campo" bind:value={usuario} maxlength="64" autocomplete="off" spellcheck="false" required /></label>
    <label class="etiqueta">{di('equipos.contrasenaCamara')} <input class="campo" type="password" bind:value={contrasena} maxlength="128" autocomplete="off" /></label>
    <div class="boton-caja"><button class="boton" disabled={probando || !ip.trim() || !usuario}>{probando ? di('equipos.probandoCamara') : di('equipos.probarCamara')}</button></div>
  </form>
  <p role="status" class:t-ok={res?.ok} class:t-aviso={!!error || (res && !res.ok)}>
    {#if error}<Icono n="aviso" t={16} /> {error}{:else if res}<Icono n={res.ok ? 'ok' : 'aviso'} t={16} /> {res.ok ? di('equipos.hayVideo') : di('equipos.sinVideo', { motivo: res.motivo ?? '' })}{#if quien}<span class="tenue"> · {quien}</span>{/if}{/if}
  </p>
  {#if res?.ok && res.basica}<p class="t-aviso"><Icono n="aviso" t={16} /> {di('equipos.pideBasica')}</p>{/if}
  {#if res?.perfiles.length}
    <div role="radiogroup" aria-label={di('equipos.perfilCamara')} class="perfiles">
      {#each res.perfiles as p (p.token)}<label class="casilla"><input type="radio" name="perfil" value={p.token} checked={(cam.perfil || res.elegido) === p.token} onchange={() => (cam.perfil = p.token)} /> {medida(p)}</label>{/each}
    </div>
  {/if}
</fieldset>

<style>
  .prueba { grid-column: 1 / -1; margin: 0.4rem 0 1.6rem; padding: 1.1rem 1.2rem 0.6rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); min-width: 0; }
  legend { padding: 0 0.4rem; font: 400 1.1rem var(--titulos); }
  .campos { display: grid; grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr)); gap: 0.9rem 1.2rem; align-items: end; margin: 0.8rem 0; }
  .boton-caja { display: flex; } p[role='status']:empty { display: none; } p[role='status'] { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; }
  .perfiles { display: grid; gap: 0.3rem; margin: 0.6rem 0 0.4rem; }
</style>
