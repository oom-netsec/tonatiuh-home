<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { useDevices, usePending } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago, ipUtil, moment, noValue } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Replacement from '#lib/devices/Replacement.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import { tick } from 'svelte';
  const r = usePending(), eq = useDevices();
  const no = use('unidentified', () => request(api.GET('/network/wifi/unidentified')), 'wifi');
  let marked = $state<string[]>([]), replaces = $state<{ mac: string; old: string | null } | null>(null);
  // Audit: a MAC that is no longer pending can't stay ticked.
  $effect(() => { const there = new Set((r.data ?? []).map((x) => x.mac)); if (marked.some((m) => !there.has(m))) marked = marked.filter((m) => there.has(m)); });
  const approve = (macs: string[]) => ui.attempt(async () => { await request(api.POST('/devices/pending', { body: { macs } })); marked = []; refresh('inventory'); }, tr('devices.approvedNoLongerFlagged'));
  /** Same brand and more than one. What looks like a known device is left out: that's resolved separately. */
  function byBrand(l: E['Pending'][]) {
    const m = new Map<string, string[]>();
    for (const x of l) if (x.vendor && !x.macChangedFrom) m.set(x.vendor, [...(m.get(x.vendor) ?? []), x.mac]);
    return [...m].filter(([, macs]) => macs.length > 1);
  }
  const all = (f: string, macs: string[]) => (ui.confirms = { title: tr('devices.approveAll2', { count: macs.length, f }), text: tr('devices.theyReNoLonger'), button: tr('devices.approve2'), run: async () => { await approve(macs); } });
  /** The same device with another MAC: changes the one on its interface with an IP set and keeps the rest. */
  // Audit: with several interfaces, which one changed is not guessed: the person picks it.
  let interfaceChooses = $state<{ e: E['Device']; mac: string } | null>(null);
  /** The picker closes first: one modal dialog at a time. */
  async function choose(x: { e: E['Device']; mac: string }, k: number) { interfaceChooses = null; await tick(); confirmMac(x.e, x.mac, k); }
  const setMac = (e: E['Device'], mac: string) => (e.interfaces.length > 1 ? (interfaceChooses = { e, mac }) : confirmMac(e, mac, 0));
  const confirmMac = (e: E['Device'], mac: string, where: number) => (ui.confirms = {
    title: tr('devices.changedMac', { name: e.name }), text: [tr('devices.macBecomesKeepsName', { mac }), e.interfaces.length > 1 ? tr('devices.inLocation', { old: e.interfaces[where]?.mac ?? '' }) : '', (e.streams ?? []).some((x) => x.secret === 'set') ? tr('devices.videoPasswordSetWithout') : ''].filter(Boolean).join(' '), danger: (e.streams ?? []).some((x) => x.secret === 'set'), button: tr('devices.assignMac'),
    run: async () => {
      const interfaces = e.interfaces.flatMap((x, k) => (k === where ? [{ mac, ipMode: x.ipMode, expectedIp: x.expectedIp }] : x.mac ? [{ mac: x.mac, ipMode: x.ipMode, expectedIp: x.expectedIp }] : []));
      await request(api.PATCH('/devices/{device}', { params: { path: { device: e.id } }, body: { revision: e.revision, changes: { name: e.name, type: e.type, interfaces } } }));
      refresh('inventory');
      ui.notify(tr('devices.nowHasNewMac', { name: e.name }));
    },
  });
</script>

<Title title={tr('devices.pending')} note={tr('devices.devicesJoinedNetworkNobody')}>
  {#snippet actions()}{#if marked.length && session.can('approve')}<button class="button main" onclick={() => approve(marked)}>{tr('devices.approve3', { count: marked.length })}</button>{/if}{/snippet}
</Title>

<Load {r} shape="table" empty={tr('devices.nothingNewNetworkEverything')}>
  {#snippet children(l)}
    {#if session.can('approve') && byBrand(l).length}<div class="row marks">{#each byBrand(l) as [f, macs] (f)}<button class="button small" onclick={() => all(f, macs)}>{tr('devices.approveAll', { f, count: macs.length })}</button>{/each}</div>{/if}
    <ul>
      {#each l as m (m.mac)}{@const changed = m.macChangedFrom ? eq.data?.find((e) => e.id === m.macChangedFrom) : undefined}
        <li>
          {#if session.can('approve')}<label class="checkbox"><input type="checkbox" value={m.mac} bind:group={marked} /><span class="viewer-only">{tr('devices.mark', { mac: m.mac })}</span></label>{/if}
          <div class="who">{#if changed}<b>{tr('devices.looksLike')} <a href="/devices/{changed.id}">{changed.name}</a>{tr('devices.newMac')}</b>{:else}<b>{m.vendor || tr('devices.unknownVendor')}</b>{/if}<a class="mono" href="/network/record/{m.mac}" aria-label={tr('devices.history', { mac: m.mac })}>{m.mac}</a>{#if m.privateMac}<span class="chip"><Icon n="info" t={14} /> {tr('devices.privateMac')}</span>{/if}</div>
          <dl><div><dt>{tr('devices.address')}</dt><dd class="mono">{ipUtil(m.ip) ?? tr('devices.noIp2')}</dd></div><div><dt>{tr('devices.where3')}</dt><dd>{m.where}</dd></div><div><dt>{tr('devices.firstSeen2')}</dt><dd>{moment(m.first)}</dd></div><div><dt>{tr('devices.lastSeen')}</dt><dd>{ago(m.last)}</dd></div></dl>
          {#if session.can('createDevice')}
            <div class="row">
              {#if changed}
                <button class="button small main" onclick={() => setMac(changed, m.mac)}>{tr('devices.assignMac')}</button>
                <button class="button small" onclick={() => (replaces = { mac: m.mac, old: changed.id })}>{tr('devices.differentDeviceReplace')}</button>
              {:else}
                <a class="button small main" href="/devices/new?mac={m.mac}">{tr('devices.addDevice')}</a>
                <button class="button small" onclick={() => (replaces = { mac: m.mac, old: null })}>{tr('devices.replacesAnother')}</button>
              {/if}
              <button class="button small" onclick={() => approve([m.mac])}>{tr('devices.justApprove')}</button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/snippet}
</Load>

<section>
  <div class="head"><h2>{tr('devices.wiFiUnidentified')}</h2></div>
  <Load r={no} empty={tr('devices.everyoneWiFiHas')}>
    {#snippet children(l)}<ul>{#each l as c (c.mac)}<li class="small"><a class="mono" href="/network/record/{c.mac}" aria-label={tr('devices.history', { mac: c.mac })}>{c.mac}</a><span class="grows">{c.ap}{c.band ? `, ${c.band}` : ''}</span><span class="nums">{c.rssi === null ? noValue() : `${c.rssi} dBm`}</span><span class="dim">{ago(c.since)}</span></li>{/each}</ul>{/snippet}
  </Load>
</section>

{#if replaces}<Replacement mac={replaces.mac} old={replaces.old} devices={eq.data ?? []} onClose={() => (replaces = null)} />{/if}

<style>
  .interfaces { display: grid; gap: 0.5rem; margin: 1rem 0; } .interfaces .button { width: 100%; justify-content: space-between; gap: 1rem; }
  li { display: grid; grid-template-columns: auto minmax(13rem, 1.1fr) 2fr auto; align-items: center; gap: 1rem 2rem; padding: 1.3rem 0; border-bottom: 1px solid var(--edge); }
  li.small { display: flex; flex-wrap: wrap; padding: 0.8rem 0; }
  .who { display: grid; gap: 0.25rem; justify-items: start; } .who b { font: 400 1.1rem var(--headings); }
  dl { display: flex; flex-wrap: wrap; gap: 0.6rem 2.2rem; margin: 0; } dt { font-size: 0.8rem; color: var(--t3); } dd { margin: 0; }
  .marks { margin-bottom: 1rem; } section { margin-top: 3.5rem; }
  @media (max-width: 1200px) { li { grid-template-columns: auto 1fr; } li > dl, li > .row { grid-column: 1 / -1; } }
</style>

<Dialog open={!!interfaceChooses} title={tr('devices.whichInterfaceChanged')} width="34rem" onClose={() => (interfaceChooses = null)}>
  {#if interfaceChooses}{@const x = interfaceChooses}
    <p>{tr('devices.hasSeveralInterfacesPick', { name: x.e.name, mac: x.mac })}</p>
    <ul class="interfaces">{#each x.e.interfaces as i, k (k)}<li><button class="button" onclick={() => choose(x, k)}><span class="mono">{i.mac ?? tr('devices.noMacYet')}</span>{#if i.ip || i.expectedIp}<span class="dim">{i.ip ?? i.expectedIp}</span>{/if}</button></li>{/each}</ul>
    <div class="dialog-footer"><button class="button floorPlan" onclick={() => (interfaceChooses = null)}>{tr('devices.cancel')}</button></div>
  {/if}
</Dialog>
