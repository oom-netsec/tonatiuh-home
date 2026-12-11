<script lang="ts">
  // «On your network» (contract 0.1): what is observed, in the inventory or not. Also the landing page while the inventory is empty.
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago, ipUtil } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('observed', () => request(api.GET('/network/observed')), 'inventory');
  const pending = $derived((r.data ?? []).filter((x) => !x.inInventory).length);
  let busy = $state(false);
  async function all() {
    busy = true;
    await ui.attempt(async () => { const { approved } = await request(api.POST('/devices/pending/all')); ui.notify(tr('home.approvedEachSuggestedName', { n: approved })); refresh('inventory'); });
    busy = false;
  }
</script>

<Title title={tr('home.network')} note={tr('home.whatTonatiuhHasSeen')}>
  {#snippet actions()}{#if session.can('approveAll') && pending}<button class="button main" disabled={busy} onclick={all}>{tr('home.approveAll')}</button>{/if}{/snippet}
</Title>
<Load {r} shape="table" empty={tr('home.nothingSeenNetworkYet')}>
  {#snippet children(l)}
    <div class="box-table"><table class="table tiles">
      <thead><tr><th>{tr('common.name')}</th><th>{tr('home.address')}</th><th>{tr('home.mac')}</th><th>{tr('home.maker')}</th><th>{tr('home.seen')}</th><th>{tr('home.now')}</th><th>{tr('home.inventory')}</th></tr></thead>
      <tbody>{#each l as x (x.mac)}<tr>
        <td class="main">{x.suggestedName ?? x.vendor ?? tr('home.noName')}</td>
        <td data-e={tr('home.address')} class="mono">{ipUtil(x.ip) ?? '—'}</td>
        <td data-e={tr('home.mac')}><a class="mono" href="/network/record/{x.mac}">{x.mac}</a></td>
        <td data-e={tr('home.maker')}>{x.vendor ?? '—'}</td>
        <td data-e={tr('home.seen')}>{ago(x.lastSeen)}</td>
        <td data-e={tr('home.now')}><State e={x.connected ? 'ok' : 'unknown'} text={false} /> {x.connected ? tr('home.connected2') : tr('home.disconnected')}</td>
        <td data-e={tr('home.inventory')}>{x.inInventory ? tr('home.inventory2') : tr('home.pendingApproval')}</td>
      </tr>{/each}</tbody>
    </table></div>
  {/snippet}
</Load>
