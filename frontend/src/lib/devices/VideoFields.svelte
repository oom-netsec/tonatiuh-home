<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { Camera, Video } from './streams';
  // `original`: el del equipo; si es ONVIF o RTSP, su opción se queda para poder regresar a ella.
  // `cam`: solo en el alta, donde ONVIF y RTSP se ofrecen y se arman.
  let { video = $bindable(), text = $bindable(), original = '', cam = $bindable() }: { video: Video; text: string; original?: Video; cam?: Camera } = $props();
  const own = $derived(original === 'onvif' || original === 'rtsp' ? original : video === 'onvif' || video === 'rtsp' ? video : null);
</script>

<label class="label">{tr('devices.video')} <select class="field" bind:value={video}><option value="">{tr('devices.noVideo')}</option><option value="tapo">{tr('devices.tapoCamera')}</option><option value="dahua">{tr('devices.dahuaRecorder')}</option>{#if cam}<option value="onvif">{tr('devices.onvifCamera')}</option><option value="rtsp">{tr('devices.rtspCamera')}</option>{:else if own}<option value={own}>{own === 'onvif' ? tr('devices.onvifCamera') : tr('devices.rtspCamera')}</option>{/if}</select></label>
{#if video === 'dahua'}<label class="label">{tr('devices.channels')} <input class="field" bind:value={text} placeholder="1-4, 6" inputmode="text" /></label>{/if}
{#if cam && (video === 'onvif' || video === 'rtsp')}
  {#if video === 'rtsp'}<label class="label">{tr('devices.rtspPath')} <input class="field mono" bind:value={cam.path} placeholder={tr('devices.stream1')} spellcheck="false" autocomplete="off" required /></label>{/if}
  <label class="label">{video === 'onvif' ? tr('devices.onvifPort') : tr('devices.rtspPort')} <input class="field" bind:value={cam.port} inputmode="numeric" placeholder={video === 'onvif' ? '80' : '554'} /></label>
{/if}
