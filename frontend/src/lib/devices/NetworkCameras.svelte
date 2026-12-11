<script lang="ts">
  // What answered WS-Discovery on the LAN. It only suggests: nothing enters the inventory until it is added.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { ago } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  let { onUse }: { onUse: (c: E['DiscoveredCamera']) => void } = $props();
  const r = use('discovered-cameras', () => request(api.GET('/cameras/discovered')), 'inventory');
  let searching = $state(false), says = $state('');
  async function search() {
    searching = true; says = '';
    try { r.data = await request(api.POST('/cameras/discover')); } catch (f) { says = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { searching = false; }
  }
</script>

<section class="network" aria-labelledby="camaras-red">
  <div class="head"><h3 id="camaras-red">{tr('devices.camerasNetwork')}</h3><button class="button small" disabled={searching} onclick={search}><Icon n="search" t={16} /> {searching ? tr('devices.lookingCameras') : tr('devices.findCameras')}</button></div>
  <p class="dim">{tr('devices.onesAnsweredOnvifHome')}</p>
  <p role="status" class="warning-t">{says}</p>
  {#if r.data?.data.length}
    <ul>
      {#each r.data.data as c, ci (ci)}
        <li>
          <div><b>{c.name ?? c.hardware ?? c.ip}</b><span class="dim mono">{c.ip}{c.mac ? ` · ${c.mac}` : ''}</span><span class="dim">{[c.hardware, ago(c.seen)].filter(Boolean).join(' · ')}</span></div>
          {#if c.device}<a class="link" href="/devices/{c.device}">{tr('devices.alreadyInventory')}</a>{:else}<button class="button small" onclick={() => onUse(c)}>{tr('devices.use2')}</button>{/if}
        </li>
      {/each}
    </ul>
  {:else if r.data}<p class="empty">{tr('devices.nothingYetFindCameras')}</p>{:else if r.error}<p class="empty">{r.error.message}</p>{/if}
</section>

<style>
  .network { margin: 0 0 1.8rem; } .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem; } h3 { font: 400 1.2rem var(--headings); margin: 0; }
  p[role='status']:empty { display: none; }
  ul { list-style: none; margin: 0.8rem 0 0; padding: 0; display: grid; gap: 0.5rem; }
  li { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem; padding: 0.7rem 0.9rem; border: 1px solid var(--edge); border-radius: var(--cut); }
  li div { display: grid; gap: 0.15rem; min-width: 0; } li span { overflow-wrap: anywhere; }
</style>
