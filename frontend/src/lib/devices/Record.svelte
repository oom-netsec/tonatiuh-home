<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import Letters from '#lib/motion/Letters.svelte';
  import { goto } from '$app/navigation';
  import { api, request, type E } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { useDevices, usePending } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { live } from '#lib/state/live.svelte';
  import { changes } from '#lib/changes';
  import { address, STAGE, ago, ipUtil, moment, type } from '#lib/format';
  import { land } from '#lib/flight';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { remove, reactivate } from './retirement';
  import Block from '#lib/network/Block.svelte';
  import { page } from '$app/state';
  import { validSince, pathName } from '#lib/back';
  import { canBlock } from '#lib/network/wifiClientDetail';
  import EditDevice from './EditDevice.svelte';
  import DeviceDetail from './DeviceDetail.svelte';
  import DeviceAgent from './DeviceAgent.svelte';
  import HistoryView from './History.svelte';
  import Presence from './Presence.svelte';
  import Replacement from './Replacement.svelte';
  import Secret from './Secret.svelte';
  import LocationSelector from './LocationSelector.svelte';

  let props: { id: string } = $props();
  const id = untrack(() => props.id), path = { device: id };
  const r = use(`equipo:${id}`, () => request(api.GET('/devices/{device}', { params: { path } })), 'inventory');
  const since = $derived(validSince(page.url.searchParams.get('since'), page.url.origin)); // regreso adaptativo
  const rWifi = use('clients', () => request(api.GET('/network/wifi/clients')), 'wifi'); // 1.19: lo del TP-Link no se bloquea desde aquí
  const rExp = use(`expediente:${id}`, () => request(api.GET('/devices/{device}/record', { params: { path, query: { days: 7 } } })), 'wifi');
  const rRev = use(`revisiones:${id}`, async () => (await request(api.GET('/devices/{device}/revisions', { params: { path, query: { limit: 30 } } }))).data, 'inventory');
  const eq = useDevices(), pa = usePending();
  let blocks = $state<string | null>(null), edits = $state(false), replaces = $state(false), secret = $state(false), moves = $state(false), location = $state.raw<E['Location'] | null>(null);
  const MON = { ping: tr('devices.ping'), tcp: tr('devices.tcpPort'), source: tr('devices.ownSource'), none: tr('devices.notMonitored') } as const;
  const MODE = { fixed: tr('common.static'), reservation: tr('common.reserved'), dhcp: 'DHCP', none: tr('devices.noIp2') } as const;

  const retire = (e: E['Device']) => (ui.confirms = { title: tr('devices.retire2', { name: e.name }), text: tr('devices.leavesMapsMonitoringKeeps'), button: tr('devices.retire'), run: async () => { await request(api.POST('/devices/{device}/retirement', { params: { path } })); refresh('inventory'); ui.notify(tr('devices.retired')); } });
  const saveLocation = () => ui.attempt(async () => { await request(location ? api.PUT('/devices/{device}/location', { params: { path }, body: location }) : api.DELETE('/devices/{device}/location', { params: { path } })); moves = false; refresh('inventory'); }, location ? tr('devices.locationSaved') : tr('devices.noLongerFloorPlan'));
  const undo = (v: E['Revision']) => (ui.confirms = { title: tr('devices.undoChange'), text: tr('devices.recordedAuditLog', { summary: v.summary, who: v.who, when: moment(v.when) }), button: tr('devices.undo'), run: async () => { await request(api.POST('/revisions/{revision}/undo', { params: { path: { revision: v.id } } })); refresh('inventory'); ui.notify(tr('devices.undone2')); } });
</script>

<Load {r} rows={8}>
  {#snippet children(e)}
    {@const status = live.states.get(e.id) ?? e.state}
    <header>
      <a class="link round" href={since ?? '/devices'} onclick={() => { try { if (since) sessionStorage.setItem('tonatiuh.back', since); } catch { /* sin scroll */ } }}>← {since ? pathName(since) : tr('devices.devices')}</a>
      <div class="height">
        <span class="frame" {@attach land(id)}><Icon n={e.icon} t={52} /></span>
        <div class="grows">
          <h1><Letters text={e.name} /></h1>
          <p class="sub"><span>{type(e.type)}{e.model ? `, ${e.model}` : ''}</span>{#if e.stage === 'retired'}<span class="chip">{STAGE.retired}</span>{:else}<span class="state"><State e={status} />{#if live.sinceOf(e)}<span class="dim">{ago(live.sinceOf(e))}</span>{/if}</span>{/if}</p>
        </div>
        {#if session.can('editDevice')}
          <div class="row">
            {#if e.stage === 'retired'}<button class="button" onclick={() => reactivate(e)}>{tr('devices.reactivate')}</button><button class="button danger" onclick={() => remove(e, () => void goto('/devices'))}>{tr('devices.delete')}</button>
            {:else}<button class="button main" onclick={() => (edits = true)}><Icon n="pencil" t={18} /> {tr('devices.edit2')}</button><button class="button" onclick={() => (replaces = true)}>{tr('devices.replace')}</button><button class="button" onclick={() => retire(e)}>{tr('devices.retire')}</button>{/if}
          </div>
        {/if}
      </div>
      <hr class="horizon" />
    </header>

    <div class="cols">
      <div class="col">
        <section>
          <h2>{tr('devices.interfaces')}</h2>
          {#each e.interfaces as i (i.id)}{@const d = address([i])}
            <dl class="data">
              <div><dt>{tr('devices.ip')}</dt><dd><span class="mono">{d?.ip ?? tr('devices.noIp2')}</span> {#if ipUtil(i.ip) || i.expectedIp || i.ipMode !== 'none'}<span class="dim">{MODE[i.ipMode]}</span>{/if}{#if !ipUtil(i.ip) && i.expectedIp}<span class="dim block">{tr('devices.notSeenNetworkRight', { ip: i.ip ? tr('devices.assignedItselfUnusableAddress') : '' })}</span>{/if}{#if d?.seenAt}<span class="warning-t block"><Icon n="warning" t={14} /> {tr('devices.sees', { seenAt: d.seenAt })}</span>{/if}</dd></div>
              <div><dt>{tr('devices.mac')}</dt><dd><span class="mono">{i.mac ?? '—'}</span>{#if i.privateMac}<span class="dim block">{tr('devices.privateMayChange')}</span>{/if}{#if i.mac}<a class="block" href="/network/record/{i.mac}">{tr('devices.signalActivity')}</a>{#if session.can('changeWifiBlock') && e.stage !== 'retired' && canBlock(i.mac, rWifi.data ?? [])}<button class="link block" onclick={() => (blocks = i.mac)}>{tr('network.blockWiFi')}</button>{/if}{/if}</dd></div>
              <div><dt>{tr('devices.vendor')}</dt><dd>{i.vendor || '—'}</dd></div>
              <div><dt>{tr('devices.connected')}</dt><dd>{i.where ?? '—'}</dd></div>
              <div><dt>{tr('devices.seen')}</dt><dd>{ago(i.view)}</dd></div>
            </dl>
          {:else}<p class="dim">{tr('devices.noInterfacesYetThey')}</p>{/each}
        </section>
        <section>
          <h2>{tr('devices.monitoringRole')}</h2>
          <dl class="data">
            <div><dt>{tr('devices.monitored')}</dt><dd>{MON[e.monitoring.type]}{e.monitoring.port ? ` ${e.monitoring.port}` : ''}</dd></div>
            <div><dt>{tr('devices.doesntAnswer')}</dt><dd>{e.monitoring.offOnPurpose ? tr('devices.normalSwitchedOffPurpose') : tr('devices.fault')}</dd></div>
            <div><dt>{tr('devices.networkRole')}</dt><dd>{[e.networkRole.ap && tr('devices.accessPoint'), e.networkRole.presence && tr('common.presence2'), e.networkRole.fixedPoint && tr('devices.fixedPoint'), e.networkRole.syslogSender && tr('devices.sendsSyslog2')].filter(Boolean).join(', ') || tr('devices.none')}</dd></div>
            <div><dt>{tr('devices.owner')}</dt><dd>{e.owner || '—'}</dd></div>
            {#if e.streams.length}<div><dt>{tr('devices.video')}</dt><dd>{tr('devices.streams', { n: e.streams.length })}, {e.streams.every((f) => f.secret === 'set') ? tr('devices.passwordSet') : tr('devices.passwordMissing')}{#if session.can('setSecret')}<button class="link set" onclick={() => (secret = true)}>{tr('devices.set')}</button>{/if}</dd></div>{/if}
            {#if e.notes}<div><dt>{tr('devices.notes')}</dt><dd>{e.notes}</dd></div>{/if}
          </dl>
        </section>
        <DeviceDetail {e} onEdit={session.can('editDevice') && e.stage !== 'retired' ? () => (edits = true) : undefined} />
        {#if session.can('createAgent') && ['computer', 'laptop', 'server'].includes(e.type)}<DeviceAgent {e} />{/if}
        <section>
          <h2>{tr('devices.changes')}</h2>
          <Load r={rRev} empty={tr('devices.nobodyHasChanged')}>
            {#snippet children(l)}
              <ul class="revs">{#each l as v (v.id)}
                <li><div class="row between"><span><b>{v.summary}</b> <span class="dim">{v.who}, {moment(v.when)}</span></span>{#if v.undone}<span class="chip">{tr('devices.undone')}</span>{:else if session.can('undo')}<button class="button small" onclick={() => undo(v)}><Icon n="undo" t={16} /> {tr('devices.undo')}</button>{/if}</div>
                  {#each changes(v.before, v.after) as d (d.k)}<p class="diff"><span class="dim-very">{d.k}</span> <s>{d.a}</s> <Icon n="arrow" t={12} /> <span>{d.d}</span></p>{/each}</li>{/each}</ul>
            {/snippet}
          </Load>
        </section>
      </div>

      <div class="col">
        <section>
          <div class="head"><h2>{tr('devices.location')}</h2>{#if session.can('moveDevice') && e.stage !== 'retired'}{#if moves}<span class="row"><button class="button small floorPlan" onclick={() => (moves = false)}>{tr('devices.cancel')}</button><button class="button small main" disabled={!location && !e.location} onclick={saveLocation}>{tr('devices.saveLocation')}</button></span>{:else}<button class="button small" onclick={() => { location = e.location; moves = true; }}><Icon n="move" t={16} /> {e.location ? tr('devices.move') : tr('devices.placeFloorPlan')}</button>{/if}{/if}</div>
          {#if moves}<LocationSelector bind:location name={e.name} />{:else if e.location}<LocationSelector location={e.location} edits={false} name={e.name} />{:else}<p class="dim">{tr('devices.noFixedLocation')}</p>{/if}
        </section>
        {#if e.networkRole.presence}<section><Presence device={id} /></section>{/if}
        <section>
          <div class="head"><h2>{tr('devices.record')}</h2><p>{tr('devices.last7Days')}</p></div>
          <Load r={rExp} empty={tr('devices.noHistoryYet')} isEmpty={(x) => !x.first}>
            {#snippet children(x)}
              <HistoryView {x} />
            {/snippet}
          </Load>
        </section>
      </div>
    </div>

    {#if edits}<EditDevice device={e} onClose={() => (edits = false)} />{/if}
    {#if blocks}{#key blocks}<Block mac={blocks} onClose={() => (blocks = null)} />{/key}{/if}
    {#if replaces}<Replacement old={e.id} devices={eq.data ?? []} listPending={pa.data ?? []} onClose={() => (replaces = false)} />{/if}
    {#if secret}<Secret device={e} onClose={() => (secret = false)} />{/if}
  {/snippet}
</Load>

<style>
  header { padding: clamp(1.2rem, 3vh, 2.4rem) 0 2rem; } .round { display: inline-block; margin-bottom: 1.2rem; }
  .height { display: flex; flex-wrap: wrap; align-items: center; gap: 1.2rem 1.8rem; margin-bottom: 1.8rem; } .height .grows { min-width: 15rem; }
  .frame { display: grid; place-items: center; width: 6.2rem; height: 6.2rem; flex: none; border: 1px solid var(--hondo); border-radius: 14px; corner-shape: bevel; color: var(--metal); background: linear-gradient(180deg, #17161a, #0b0b0d); box-shadow: inset 0 1px 0 rgb(255 244 207 / 0.25); }
  .sub { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem 1.6rem; margin: 0.6rem 0 0; color: var(--t2); } .state { display: inline-flex; gap: 0.7rem; }
  .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.25fr); gap: 2.6rem clamp(2rem, 5vw, 5.5rem); } .col { display: grid; gap: 2.8rem; align-content: start; min-width: 0; }
  h2 { margin-bottom: 0.6rem; } .head h2 { margin: 0; } .head { align-items: center; min-height: 2.4rem; }
  .data { margin: 0 0 1rem; } .data div { display: grid; grid-template-columns: 9rem 1fr; gap: 1rem; padding: 0.65rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; overflow-wrap: anywhere; } .block { display: flex; align-items: center; gap: 0.4rem; font-size: 0.85rem; } a.block, button.block { min-height: 1.75rem; }
  .set { margin-left: 0.8rem; }
  .revs li { padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .revs b { font-weight: 500; } .diff { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0.35rem 0 0; font-size: 0.86rem; overflow-wrap: anywhere; } .diff s { color: var(--t3); }
  @media (max-width: 980px) { .cols { grid-template-columns: minmax(0, 1fr); } } @media (max-width: 620px) { .frame { width: 4.4rem; height: 4.4rem; } .data div { grid-template-columns: 7rem 1fr; } }
</style>
