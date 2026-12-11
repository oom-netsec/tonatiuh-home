<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { Camera, Video } from './streams';
  // `original`: the device's own; if it is ONVIF or RTSP, its option stays so you can go back to it.
  // `cam`: only when adding, where ONVIF and RTSP are offered and built.
  let { video = $bindable(), text = $bindable(), original = '', cam = $bindable() }: { video: Video; text: string; original?: Video; cam?: Camera } = $props();
  const own = $derived(original === 'onvif' || original === 'rtsp' ? original : video === 'onvif' || video === 'rtsp' ? video : null);
</script>

<label class="label">{tr('devices.video')} <select class="field" bind:value={video}><option value="">{tr('devices.noVideo')}</option><option value="tapo">{tr('devices.tapoCamera')}</option><option value="dahua">{tr('devices.dahuaRecorder')}</option>{#if cam}<option value="onvif">{tr('devices.onvifCamera')}</option><option value="rtsp">{tr('devices.rtspCamera')}</option>{:else if own}<option value={own}>{own === 'onvif' ? tr('devices.onvifCamera') : tr('devices.rtspCamera')}</option>{/if}</select></label>
{#if video === 'dahua'}<label class="label">{tr('devices.channels')} <input class="field" bind:value={text} placeholder="1-4, 6" inputmode="text" /></label>{/if}
{#if cam && (video === 'onvif' || video === 'rtsp')}
  {#if video === 'rtsp'}<label class="label">{tr('devices.rtspPath')} <input class="field mono" bind:value={cam.path} placeholder={tr('devices.stream1')} spellcheck="false" autocomplete="off" required /></label>{/if}
  <label class="label">{video === 'onvif' ? tr('devices.onvifPort') : tr('devices.rtspPort')} <input class="field" bind:value={cam.port} inputmode="numeric" placeholder={video === 'onvif' ? '80' : '554'} /></label>
{/if}
