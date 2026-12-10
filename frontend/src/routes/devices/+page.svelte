<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { useDevices, usePending, useRetired } from '#lib/state/readings';
  import { use } from '#lib/state/resource.svelte';
  import { api, request } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  import { live } from '#lib/state/live.svelte';
  import { searchable, address, STAGE, ago, type } from '#lib/format';
  import { remove, reactivate } from '#lib/devices/retirement';
  import { labelsOf, same, takesAll, expires, type Expires } from '#lib/devices/detail';
  import { replaceState } from '$app/navigation';
  import { takeOff } from '#lib/flight';
  import type { E } from '#lib/api/client';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import Ip from '#lib/components/Ip.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { macDetail } from '#lib/network/wifiClientDetail';
  import Title from '#lib/components/Title.svelte';

  const active = useDevices(), retired = useRetired(), pa = usePending();
  let q = $state(page.url.searchParams.get('q') ?? ''), stage = $state<'active' | 'retired'>('active'), status = $state(''), t = $state('');
  // Etiquetas y garantía se quedan en la dirección, para compartirla.
  const asks = page.url.searchParams;
  let labels = $state.raw(asks.getAll('label').slice(0, 12).map((x) => x.slice(0, 24))), gar = $state<Expires>(asks.get('warranty') === 'soon' ? 'soon' : asks.get('warranty') === 'expired' ? 'expired' : ''), groupBy = $state(asks.get('groups') === 'label');
  const openGroups = untrack(() => labels.length > 0 || groupBy);
  function records() { const u = new URL(location.href); for (const k of ['label', 'warranty', 'groups']) u.searchParams.delete(k); for (const x of labels) u.searchParams.append('label', x); if (gar) u.searchParams.set('warranty', gar); if (groupBy) u.searchParams.set('groups', 'label'); replaceState(u, {}); }
  const set = (x: string) => labels.some((y) => same(y) === same(x));
  function toggles(x: string) { labels = set(x) ? labels.filter((y) => same(y) !== same(x)) : [...labels, x]; records(); }
  const r = $derived(stage === 'retired' ? retired : active);
  const stateOf = (e: E['Device']) => live.states.get(e.id) ?? e.state;
  const types = $derived([...new Set((r.data ?? []).map((e) => e.type))].sort((a, b) => type(a).localeCompare(type(b))));
  const WEIGHT = { down: 0, warning: 1, unknown: 2, ok: 3 };
  const passes = (e: E['Device']) => (!t || e.type === t) && (!status || stateOf(e) === status) && takesAll(e, labels) && (!gar || expires(e) === gar)
    && (!q || searchable(`${e.name} ${type(e.type)} ${e.vendor} ${e.model} ${e.owner} ${e.serial ?? ''} ${(e.labels ?? []).join(' ')} ${e.interfaces.map((i) => `${i.ip} ${i.expectedIp} ${i.mac} ${i.where}`).join(' ')}`).includes(searchable(q)));
  const list = $derived((r.data ?? []).filter(passes).sort((a, b) => WEIGHT[stateOf(a)] - WEIGHT[stateOf(b)] || a.name.localeCompare(b.name)));
  const all = $derived(labelsOf(r.data ?? [])), visible = $derived([...all.map((x) => x.label), ...labels.filter((x) => !all.some((y) => same(y.label) === same(x)))]);
  // Un equipo con dos etiquetas sale en los dos grupos; la cuenta de arriba no lo repite.
  const groups = $derived(groupBy ? [...labelsOf(list).map((x) => ({ name: x.label, l: list.filter((e) => takesAll(e, [x.label])) })), { name: '', l: list.filter((e) => !e.labels?.length) }].filter((g) => g.l.length || !list.length) : [{ name: '', l: list }]);
  const hasFilters = $derived(!!(q || t || status || labels.length || gar));
  function openGroup(e: E['Device'], ev: MouseEvent) {
    if (ev.ctrlKey || ev.metaKey || ev.button) return;
    const m = (ev.currentTarget as HTMLElement).closest('tr')?.querySelector('.frame');
    if (m) takeOff(e.id, m);
  }
  // La MAC de la ficha Wi-Fi: la misma regla que el mapa, con la lista del Wi-Fi.
  const rWifi = use('clients', () => request(api.GET('/network/wifi/clients')), 'wifi');
  const withWifi = (e: E['Device']) => macDetail(e, rWifi.data ?? []);
  const GRAVE = { down: 0, warning: 1, unknown: 2, ok: 3 } as Record<string, number>;
  const order = new Order<E['Device']>('devices', { device: (e) => e.name, state: (e) => GRAVE[stateOf(e)] ?? null, address: (e) => address(e.interfaces)?.ip ?? null, connected: (e) => e.interfaces[0]?.where ?? null, owner: (e) => e.owner || null, seen: (e) => { const v = e.interfaces.map((i) => i.view).filter(Boolean).sort().at(-1); return v ? Date.parse(v) : null; } }); // 1.20: dentro de cada grupo
</script>

<Title title={tr('devices.devices')}>
  {#snippet actions()}
    {#if pa.data?.length}<a class="button" href="/devices/pending"><Icon n="warning" t={18} /> {tr('devices.approve', { n: pa.data.length })}</a>{/if}
    {#if session.can('createDevice')}<button class="button main" onclick={() => goto('/devices/new')}><Icon n="more" t={18} /> {tr('devices.addDevice')}</button>{/if}
  {/snippet}
</Title>

<div class="row filters">
  <label class="grows finder"><span class="viewer-only">{tr('devices.searchDevices')}</span><Icon n="search" t={18} /><input class="field" bind:value={q} placeholder={tr('devices.nameIpMacVendor')} /></label>
  <label><span class="viewer-only">{tr('devices.type')}</span><select class="field" bind:value={t}><option value="">{tr('devices.allTypes')}</option>{#each types as x (x)}<option value={x}>{type(x)}</option>{/each}</select></label>
  <label><span class="viewer-only">{tr('devices.status')}</span><select class="field" bind:value={status}><option value="">{tr('devices.anyStatus')}</option><option value="ok">{tr('devices.online')}</option><option value="warning">{tr('devices.warning')}</option><option value="down">{tr('devices.down')}</option><option value="unknown">{tr('devices.noData')}</option></select></label>
  <label><span class="viewer-only">{tr('devices.warranty')}</span><select class="field" bind:value={gar} onchange={records}><option value="">{tr('devices.anyWarranty')}</option><option value="soon">{tr('devices.aboutExpire60Days')}</option><option value="expired">{tr('devices.expired')}</option></select></label>
  <button class="button" aria-pressed={stage === 'retired'} onclick={() => (stage = stage === 'retired' ? 'active' : 'retired')}>{tr('devices.retired2')}</button>
</div>
{#if visible.length}<details class="collapsible labels" open={openGroups}><summary>{labels.length ? tr('devices.nLabels', { n: labels.length }) : tr('devices.tags')}</summary>
  <div class="row" role="group" aria-label={tr('devices.allChosenOnes')}>{#each visible as x (same(x))}<button class="chip" aria-pressed={set(x)} onclick={() => toggles(x)}>{#if set(x)}<Icon n="ok" t={14} /> {/if}{x}</button>{/each}</div>
  <label class="checkbox"><input type="checkbox" bind:checked={groupBy} onchange={records} /> {tr('devices.groupTag')}</label>
</details>{/if}

<Load {r} shape="table" rows={8}>
  {#snippet children()}
    <p class="dim account">{tr('devices.devices2', { n: list.length })}</p>
    {#each groups as g (g.name)}
    {#if groupBy}<h2>{g.name || tr('devices.noTag')} <span class="dim">{g.l.length}</span></h2>{/if}
    <div class="box-table"><Sort or={order} /><table class="table tiles">
      <thead><tr><SortHeader or={order} k="device">{tr('devices.device2')}</SortHeader><SortHeader or={order} k="state">{tr('devices.status')}</SortHeader><SortHeader or={order} k="address">{tr('devices.address')}</SortHeader><SortHeader or={order} k="connected">{tr('devices.connected')}</SortHeader><SortHeader or={order} k="owner">{tr('devices.owner')}</SortHeader><SortHeader or={order} k="seen" class="right">{tr('devices.seen')}</SortHeader>{#if stage === 'retired' && session.can('reactivateDevice')}<th></th>{/if}</tr></thead>
      <tbody>
        {#each order.sort(g.l) as e (e.id)}
          <tr>
            <td class="main"><a class="name" href="/devices/{e.id}" onclick={(ev) => openGroup(e, ev)}><span class="frame"><Icon n={e.icon} t={22} /></span><span><b>{e.name}</b><small>{type(e.type)}{e.vendor ? `, ${e.vendor}` : ''}</small>{#if e.labels?.length}<small class="tags">{e.labels.slice(0, 3).join(' · ')}{e.labels.length > 3 ? ` ${tr('devices.moreAnd', { n: e.labels.length - 3 })}` : ''}</small>{/if}</span></a>{#if withWifi(e)}<button class="button small icon floorPlan ficha-w" aria-label={tr('common.wiFiDetails2', { name: e.name })} title={tr('common.wiFiDetails')} onclick={() => (ui.wifiClientDetail = { mac: withWifi(e)!, name: e.name })}><Icon n="ap" t={16} /></button>{/if}</td>
            <td data-e={tr('devices.status')}>{#if e.stage === 'retired'}<span class="dim-very">{STAGE.retired}</span>{:else}<span><State e={stateOf(e)} />{#if stateOf(e) !== 'ok' && live.sinceOf(e)}<small>{ago(live.sinceOf(e))}</small>{/if}</span>{/if}</td>
            <td data-e={tr('devices.address')}><Ip interfaces={e.interfaces} nothing="—" /></td>
            <td data-e={tr('devices.connected')}>{e.interfaces[0]?.where ?? '—'}</td>
            <td data-e={tr('devices.owner')}>{e.owner || '—'}</td>
            <td data-e={tr('devices.seen')} class="right">{ago(e.interfaces[0]?.view)}</td>
            {#if stage === 'retired' && session.can('reactivateDevice')}<td class="right"><div class="row buttons"><button class="button small" onclick={() => reactivate(e)}>{tr('devices.reactivate')}</button><button class="button small danger" onclick={() => remove(e)}>{tr('devices.delete')}</button></div></td>{/if}
          </tr>
        {:else}<tr><td colspan="7" class="dim">{hasFilters ? tr('devices.nothingMatchesSearch') : tr('devices.noDevicesYet')}</td></tr>{/each}
      </tbody>
    </table></div>
    {/each}
  {/snippet}
</Load>

<style>
  .filters { margin-bottom: 1.4rem; } .filters select { min-width: 11rem; }
  .finder { position: relative; min-width: 15rem; } .finder :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .finder .field { padding-left: 2.6rem; }
  .labels { margin: -0.4rem 0 1.2rem; } .labels .row { gap: 0.45rem; margin-bottom: 0.6rem; } .labels .chip { background: none; cursor: pointer; min-height: 2.2rem; } .labels .chip[aria-pressed='true'] { border-color: var(--metal); color: var(--t1); } h2 { margin: 2rem 0 0.6rem; } h2 .dim { font-size: 0.85rem; } .tags { color: var(--t2); }
  .account { font-size: 0.85rem; margin-bottom: 1rem; }
  .name { display: flex; align-items: center; gap: 1rem; } .name b { display: block; font-weight: 500; }
  .frame { display: grid; place-items: center; width: 2.6rem; height: 2.6rem; flex: none; border: 1px solid var(--filo-fuerte); border-radius: 6px; corner-shape: bevel; color: var(--metal); background: var(--fondo-1); }
  .name:hover .frame { border-color: var(--metal); }
  .buttons { justify-content: flex-end; gap: 0.4rem; flex-wrap: nowrap; }
  small { display: block; font-size: 0.8rem; color: var(--t3); }
</style>
