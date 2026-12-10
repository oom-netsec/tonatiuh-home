<script lang="ts">
  // Lo mínimo para dar de alta un equipo detectado; el resto se completa en su expediente.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { useCatalogs } from '#lib/state/readings';
  import { ipUtil, type as typeName } from '#lib/format';
  import Dialog from '#lib/components/Dialog.svelte';
  let { mac, onClose, onCreate }: { mac: E['Pending']; onClose: () => void; onCreate: (e: E['Device']) => void } = $props();
  const cat = useCatalogs();
  let name = $state(''), type = $state(''), error = $state(''), busy = $state(false);
  async function create(ev: SubmitEvent) {
    ev.preventDefault();
    busy = true;
    try { onCreate(await request(api.POST('/devices', { body: { name: name.trim(), type, icon: type, macs: [mac.mac] } }))); } catch (f) { error = f instanceof Failure ? f.message : tr('network.somethingWentWrong'); } finally { busy = false; }
  }
</script>

<Dialog open title={tr('network.approveDevice')} {onClose}>
  <form onsubmit={create}>
    <p class="dim">{tr('network.seen', { vendor: mac.vendor || tr('network.unknownVendor'), where: mac.where, ip: ipUtil(mac.ip) ? tr('network.withIp', { ip: mac.ip }) : '' })} <span class="mono">{mac.mac}</span>{mac.privateMac ? tr('network.macPrivateMayChange') : ''}</p>
    <label class="label">{tr('network.name')} <input class="field" bind:value={name} required maxlength="40" /></label>
    <label class="label">{tr('network.type')} <select class="field" bind:value={type} required><option value="" disabled>{tr('network.choose')}</option>{#each cat.data?.types ?? [] as t (t)}<option value={t}>{typeName(t)}</option>{/each}</select></label>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('network.cancel')}</button><button class="button main" disabled={busy || !name.trim() || !type}>{tr('network.add')}</button></div>
  </form>
</Dialog>

<style>form { display: grid; gap: 1rem; }</style>
