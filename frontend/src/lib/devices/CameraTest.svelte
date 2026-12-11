<script lang="ts">
  // Test a camera before adding it (Tapo and Dahua try the same stream they will get; Dahua on its first channel). The password only travels in the test: it is cleared when done and never shown back.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import Icon from '#lib/components/Icon.svelte';
  import type { Camera } from './streams';
  let { type, cam = $bindable(), ip = $bindable(), channel = null }: { type: 'onvif' | 'rtsp' | 'tapo' | 'dahua'; cam: Camera; ip: string; channel?: number | null } = $props();
  let user = $state(''), password = $state(''), testing = $state(false), result = $state.raw<E['TestResult'] | null>(null), error = $state('');
  async function test(ev: SubmitEvent) {
    ev.preventDefault();
    testing = true; error = ''; result = null;
    const key = password;
    password = ''; // does not stay on screen, however it turns out
    try {
      result = await request(api.POST('/cameras/test', { body: { ip: ip.trim(), type, channel: type === 'dahua' ? channel : null, port: (type === 'onvif' || type === 'rtsp') && cam.port.trim() ? Number(cam.port) : null, path: type === 'rtsp' ? cam.path || null : null, profile: type === 'onvif' ? cam.profile || null : null, user, password: key } }));
    } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { testing = false; }
  }
  const who = $derived(result ? [[result.vendor, result.model].filter(Boolean).join(' '), result.version].filter(Boolean).join(', ') : '');
  const measure = (p: E['TestResult']['profiles'][number]) => [p.name, p.width && p.height ? `${p.width} × ${p.height}` : null, p.codec].filter(Boolean).join(', ');
</script>

<fieldset class="test">
  <legend>{tr('devices.testBeforeAdding')}</legend>
  <p class="dim">{tr('devices.readsCameraOnceWithout')}</p>
  <form class="fields" onsubmit={test}>
    <label class="label">{tr('devices.cameraIp')} <input class="field mono" bind:value={ip} inputmode="decimal" spellcheck="false" autocomplete="off" required /></label>
    <label class="label">{tr('devices.user2')} <input class="field" bind:value={user} maxlength="64" autocomplete="off" spellcheck="false" required /></label>
    <label class="label">{tr('devices.password3')} <input class="field" type="password" bind:value={password} maxlength="128" autocomplete="off" /></label>
    <div class="box-button"><button class="button" disabled={testing || !ip.trim() || !user}>{testing ? tr('devices.testing') : tr('devices.test')}</button></div>
  </form>
  <p role="status" class:t-ok={result?.ok} class:warning-t={!!error || (result && !result.ok)}>
    {#if error}<Icon n="warning" t={16} /> {error}{:else if result}<Icon n={result.ok ? 'ok' : 'warning'} t={16} /> {result.ok ? tr('devices.video2') : tr('devices.noVideo2', { reason: result.reason ?? '' })}{#if who}<span class="dim"> · {who}</span>{/if}{/if}
  </p>
  {#if result?.ok && result.basic}<p class="warning-t"><Icon n="warning" t={16} /> {tr('devices.cameraAskedUnencryptedUser')}</p>{/if}
  {#if result?.profiles.length}
    <div role="radiogroup" aria-label={tr('devices.profile')} class="profiles">
      {#each result.profiles as p (p.token)}<label class="checkbox"><input type="radio" name="perfil" value={p.token} checked={(cam.profile || result.chosen) === p.token} onchange={() => (cam.profile = p.token)} /> {measure(p)}</label>{/each}
    </div>
  {/if}
</fieldset>

<style>
  .test { grid-column: 1 / -1; margin: 0.4rem 0 1.6rem; padding: 1.1rem 1.2rem 0.6rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); min-width: 0; }
  legend { padding: 0 0.4rem; font: 400 1.1rem var(--headings); }
  .fields { display: grid; grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr)); gap: 0.9rem 1.2rem; align-items: end; margin: 0.8rem 0; }
  .box-button { display: flex; } p[role='status']:empty { display: none; } p[role='status'] { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; }
  .profiles { display: grid; gap: 0.3rem; margin: 0.6rem 0 0.4rem; }
</style>
