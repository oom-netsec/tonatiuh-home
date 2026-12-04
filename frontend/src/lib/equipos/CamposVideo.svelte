<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { Camara, Video } from './flujos';
  // `original`: el del equipo; si es ONVIF o RTSP, su opción se queda para poder regresar a ella.
  // `cam`: solo en el alta, donde ONVIF y RTSP se ofrecen y se arman (contrato 1.13).
  let { video = $bindable(), texto = $bindable(), original = '', cam = $bindable() }: { video: Video; texto: string; original?: Video; cam?: Camara } = $props();
  const propio = $derived(original === 'onvif' || original === 'rtsp' ? original : video === 'onvif' || video === 'rtsp' ? video : null);
</script>

<label class="etiqueta">{di('equipos.video')} <select class="campo" bind:value={video}><option value="">{di('equipos.daVideo')}</option><option value="tapo">{di('equipos.camaraTapo')}</option><option value="dahua">{di('equipos.grabadorDahua')}</option>{#if cam}<option value="onvif">{di('equipos.camaraOnvif')}</option><option value="rtsp">{di('equipos.camaraRtsp')}</option>{:else if propio}<option value={propio}>{propio === 'onvif' ? di('equipos.camaraOnvif') : di('equipos.camaraRtsp')}</option>{/if}</select></label>
{#if video === 'dahua'}<label class="etiqueta">{di('equipos.canales')} <input class="campo" bind:value={texto} placeholder="1-4, 6" inputmode="text" /></label>{/if}
{#if cam && (video === 'onvif' || video === 'rtsp')}
  {#if video === 'rtsp'}<label class="etiqueta">{di('equipos.rutaRtsp')} <input class="campo mono" bind:value={cam.ruta} placeholder={di('equipos.rutaEjemplo')} spellcheck="false" autocomplete="off" required /></label>{/if}
  <label class="etiqueta">{video === 'onvif' ? di('equipos.puertoOnvif') : di('equipos.puertoRtsp')} <input class="campo" bind:value={cam.puerto} inputmode="numeric" placeholder={video === 'onvif' ? '80' : '554'} /></label>
{/if}
