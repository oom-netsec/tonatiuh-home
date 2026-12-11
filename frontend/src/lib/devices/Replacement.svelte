<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh } from '#lib/state/resource.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import { untrack } from 'svelte';
  let { old = null, mac = '', devices, listPending = [], onClose }: { old?: string | null; mac?: string; devices: E['Device'][]; listPending?: E['Pending'][]; onClose: () => void } = $props();
  let v = $state(untrack(() => old ?? '')), m = $state(untrack(() => mac)), plan = $state.raw<E['Plan'] | null>(null), error = $state(''), busy = $state(false);
  const ok = $derived(/^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(m.trim().toLowerCase()));
  async function view() {
    error = '';
    try { plan = await request(api.GET('/devices/replacement', { params: { query: { old: v, mac: m.trim().toLowerCase() } } })); } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); }
  }
  async function run() {
    busy = true;
    error = '';
    try {
      const e = await request(api.POST('/devices/replacement', { body: { old: v, mac: m.trim().toLowerCase() } }));
      refresh('inventory');
      ui.notify(tr('devices.wasReplaced', { name: e.name }));
      onClose();
      void goto(`/devices/${e.id}`);
    } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { busy = false; }
  }
</script>

<Dialog open title={tr('devices.replaceDevice')} {onClose} width="38rem">
  <div class="body">
    <label class="label">{tr('devices.deviceGoingOut')} <select class="field" bind:value={v} disabled={!!old} onchange={() => (plan = null)}><option value="" disabled>{tr('devices.choose')}</option>{#each devices.filter((e) => e.stage !== 'retired') as e (e.id)}<option value={e.id}>{e.name}</option>{/each}</select></label>
    <label class="label">{tr('devices.macNewDevice')} <input class="field mono" bind:value={m} list="macs-nuevas" placeholder="00:00:5e:00:53:…" spellcheck="false" disabled={!!mac} oninput={() => (plan = null)} /></label>
    <datalist id="macs-nuevas">{#each listPending as x (x.mac)}<option value={x.mac}>{tr('devices.en', { vendor: x.vendor, where: x.where })}</option>{/each}</datalist>
    {#if plan}
      <div class="plan arrives">
        <h3>{tr('devices.inherits', { name: plan.name })}</h3><p class="dim">{plan.inherits.join(', ')}.</p>
        <h3>{tr('devices.leftDoHand')}</h3><ol>{#each plan.steps as p, pi (pi)}<li>{p}</li>{:else}<li>{tr('devices.nothing')}</li>{/each}</ol>
      </div>
    {/if}
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="dialog-footer">
      <button class="button floorPlan" onclick={onClose}>{tr('devices.cancel')}</button>
      {#if plan}<button class="button main" disabled={busy} onclick={run}>{tr('devices.replace')}</button>{:else}<button class="button main" disabled={!v || !ok} onclick={view}>{tr('devices.previewChange')}</button>{/if}
    </div>
  </div>
</Dialog>

<style>.body { display: grid; gap: 1.1rem; } .plan { display: grid; gap: 0.4rem; padding-top: 0.6rem; border-top: 1px solid var(--edge-strong); } ol { list-style: decimal; padding-left: 1.3rem; display: grid; gap: 0.35rem; }</style>
