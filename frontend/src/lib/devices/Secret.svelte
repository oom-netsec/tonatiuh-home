<script lang="ts">
  // La contraseña del equipo se escribe una vez y va directo al almacén de secretos: la interfaz nunca la vuelve a leer.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh } from '#lib/state/resource.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  let { device, onClose }: { device: E['Device']; onClose: () => void } = $props();
  let user = $state(''), password = $state(''), error = $state('');
  async function set(ev: SubmitEvent) {
    ev.preventDefault();
    try { await request(api.PUT('/devices/{device}/secret', { params: { path: { device: device.id } }, body: { user, password } })); refresh('inventory'); ui.notify(tr('devices.passwordSaved')); onClose(); } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { password = ''; }
  }
</script>

<Dialog open title={tr('devices.password', { name: device.name })} {onClose}>
  <form onsubmit={set} autocomplete="off">
    <p class="dim">{tr('devices.deviceOwnAccountStored')}</p>
    <label class="label">{tr('devices.user')} <input class="field" bind:value={user} required autocomplete="off" /></label>
    <label class="label">{tr('devices.password2')} <input class="field" type="password" bind:value={password} required autocomplete="new-password" /></label>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('devices.cancel')}</button><button class="button main">{tr('devices.save')}</button></div>
  </form>
</Dialog>

<style>form { display: grid; gap: 1rem; }</style>
