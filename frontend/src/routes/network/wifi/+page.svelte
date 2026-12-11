<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { atAddress } from '#lib/state/address';
  import { page } from '$app/state';
  import { channelBand, searchable, ago, ipUtil, num, noValue, speed } from '#lib/format';
  import { useBlocks, useDevices, useSwitch } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import Blocked, { unblock } from '#lib/network/Blocked.svelte';
  import Block from '#lib/network/Block.svelte';
  import Moves from '#lib/network/Moves.svelte';
  import Discards from '#lib/network/Discards.svelte';
  import WifiFloorPlan from '#lib/home/WifiFloorPlan.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import Load from '#lib/components/Load.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Signal from '#lib/components/Signal.svelte';
  import Title from '#lib/components/Title.svelte';

  const rAps = use('aps', () => request(api.GET('/network/wifi/aps')), 'wifi');
  const rCli = use('clients', () => request(api.GET('/network/wifi/clients')), 'wifi');
  // 1.17: without controller data, the list has only the TP-Link's clients; that's said at the top so it isn't taken for the usual one.
  const rF = use('sources', () => request(api.GET('/settings/sources')), 'sources');
  const ewcBad = $derived(rF.data?.some((f) => f.id === 'ewc' && f.state !== 'ok') ?? false);
  const rBlo = useBlocks(), away = $derived(new Map(rBlo.data?.blocked?.map((b) => [b.mac, b]))), blocks = $derived(session.can('changeWifiBlock') && !!rBlo.data && rBlo.data.state !== 'not_configured');
  let removes = $state<string | null>(null);
  let ap = $state(page.url.searchParams.get('ap') ?? ''), q = $state(page.url.searchParams.get('q') ?? '');
  $effect(() => atAddress({ ap, q })); // coming back from a device keeps them
  const eq = useDevices(), sw = useSwitch();
  const measured = $derived((rCli.data ?? []).flatMap((c) => (c.rssi === null ? [] : [c.rssi])));
  const avg = $derived(measured.length ? Math.round(measured.reduce((a, b) => a + b, 0) / measured.length) : null);
  /** The chosen access point; otherwise the living-room one (the one watched in the previous app) or the one that discards most. */
  const portOf = (a: E['Ap']) => sw.data?.ports.find((p) => p.macs.some((m) => m.device && m.device === a.device)) ?? sw.data?.ports.find((p) => p.neighbor?.name.toLowerCase() === a.name.toLowerCase());
  const withPort = $derived((rAps.data ?? []).flatMap((a) => { const p = portOf(a); return p ? [{ a, p }] : []; }));
  const desc = $derived(withPort.find((x) => x.a.name === ap) ?? (ap ? undefined : [...withPort].sort((x, y) => (y.p.discards ?? 0) - (x.p.discards ?? 0))[0]));
  const CAL = { good: tr('network.good'), regular: tr('network.fair'), bad: tr('network.poor'), no_clients: tr('network.noClients'), no_signal: tr('network.signalNotMeasured') } as const;
  // 1.20: sort by column; with no sort chosen, the usual one (best signal first)
  const order = new Order<E['WifiClient']>('wifi', { device: (c) => c.name ?? c.mac, signal: (c) => c.rssi, point: (c) => c.ap, network: (c) => c.ssid, band: (c) => c.band, speed: (c) => c.mbps, since: (c) => (c.since ? Date.parse(c.since) : null) });
  const clients = $derived((rCli.data ?? []).filter((c) => (!ap || c.ap === ap) && (!q || searchable(`${c.name ?? ''} ${c.ip ?? ''} ${c.mac} ${c.ssid ?? ''}`).includes(searchable(q)))).sort((a, b) => (b.rssi ?? -Infinity) - (a.rssi ?? -Infinity) || a.mac.localeCompare(b.mac)));
</script>

<Title title={tr('network.wiFi')} note={avg == null ? undefined : tr('network.averageSignalAcrossHouse', { avg })} />

<Load r={rAps} shape="cards" empty={tr('network.noAccessPointResponding')}>
  {#snippet children(aps)}
    <div class="aps">
      {#each aps as a (a.name)}
        <button class="ap" aria-pressed={ap === a.name} onclick={() => (ap = ap === a.name ? '' : a.name)}>
          <span class="height"><b>{a.name}</b><span class="dim">{a.model}</span></span>
          <span class="people"><NumberText v={a.clients} metal /><span class="dim">{tr('network.clients3', { n: a.clients })}{a.averageSignal != null ? `, ${a.averageSignal} dBm` : ''}</span></span>
          <span class="cal {a.quality}">{CAL[a.quality]}</span>
          {#each a.radios as r (r.band)}
            <span class="radio" class:off={!r.on}>
              <span>{r.band}</span><span class="nums">{r.on ? tr('network.channelMhz', { channel: r.channel ?? '?', width: r.widthMhz ?? '?' }) : (r.offReason ?? tr('common.v_off'))}</span>
              {#if r.on}<span class="use"><i data-grows="x" style:transform="scaleX({(r.channelUtilization ?? 0) / 100})" class:height={(r.channelUtilization ?? 0) > 60}></i></span><span class="nums pct">{r.channelUtilization == null ? tr('network.noData') : `${num(r.channelUtilization)} %`}</span>{/if}
            </span>
          {/each}
        </button>
      {/each}
    </div>
  {/snippet}
</Load>

{#if rAps.data && eq.data}<WifiFloorPlan aps={rAps.data} devices={eq.data} bind:ap />{/if}

<div class="two">
  <section>
    {#if ewcBad}<p class="warning-t row" role="alert"><Icon n="warning" t={18} /> {tr('network.controllerHasNotReported')}</p>{/if}
    <div class="head"><h2>{ap ? tr('network.en', { ap }) : tr('network.clients')}</h2><p>{tr('network.clients2', { n: clients.length })}{#if ap}. <button class="link" onclick={() => (ap = '')}>{tr('network.showAll')}</button>{/if}</p></div>
    <label class="finder"><span class="viewer-only">{tr('network.searchClients')}</span><Icon n="search" t={18} /><input class="field" bind:value={q} placeholder={tr('network.nameIpMacNetwork')} /></label>
    <Load r={rCli} shape="table" empty={tr('network.nobodyWiFiRight')}>
      {#snippet children()}
        <div class="box-table">
          <Sort or={order} /><table class="table tiles">
            <thead><tr><SortHeader or={order} k="device">{tr('network.device')}</SortHeader><SortHeader or={order} k="signal">{tr('network.signal')}</SortHeader><SortHeader or={order} k="point">{tr('network.accessPoint')}</SortHeader><SortHeader or={order} k="network">{tr('network.network')}</SortHeader><SortHeader or={order} k="band">{tr('network.band')}</SortHeader><SortHeader or={order} k="speed" class="right">{tr('network.speed')}</SortHeader><SortHeader or={order} k="since" class="right">{tr('network.since')}</SortHeader>{#if blocks}<th><span class="viewer-only">{tr('network.actions')}</span></th>{/if}</tr></thead>
            <tbody>
              {#each order.sort(clients) as c (c.mac)}{@const b = away.get(c.mac)}
                <tr>
                  <td class="main"><span>{#if c.device}<a href="/devices/{c.device}">{c.name}</a>{:else}<a class="warning-t" href="/network/record/{c.mac}">{tr('network.unidentified')}</a>{/if}<small class="mono">{ipUtil(c.ip) ?? c.mac}</small><button class="button small icon floorPlan" aria-label={tr('common.wiFiDetails2', { name: c.name ?? c.mac })} title={tr('common.wiFiDetails')} onclick={() => (ui.wifiClientDetail = { mac: c.mac, name: c.name })}><Icon n="ap" t={16} /></button>{#if b}<span class="chip"><Icon n="lock" t={14} /> {b.type === 'manual' ? tr('network.blocked2') : b.type === 'from_controller' ? tr('network.excludedController') : tr('network.excludedReasonUnknown')}</span>{/if}</span></td>
                  <td data-e={tr('network.signal')}><a class="signal" href="/network/record/{c.mac}"><span class="viewer-only">{tr('network.signal2', { name: c.name ?? c.mac })} </span><Signal rssi={c.rssi} quality={c.quality} /></a>{#if c.via === 'tplink' && c.rssi === null}<small>{tr('common.tpLinkDoesNot')}</small>{/if}{#if c.snr !== null}<small>{tr('network.snr', { snr: c.snr })}</small>{/if}</td>
                  <td data-e={tr('network.accessPoint')}>{#if c.via === 'tplink'}{tr('common.viaTpLink')}{:else}{c.ap}{/if}</td><td data-e={tr('network.network')}>{c.ssid ?? noValue()}</td><td data-e={tr('network.band')} class="nums">{channelBand(c)}</td>
                  <td data-e={tr('network.speed')} class="right nums">{speed(c.mbps) ?? noValue()}</td><td data-e={tr('network.since')} class="right">{ago(c.since)}</td>
                  {#if blocks}<td class="right">{#if !b}{#if c.blockable}<button class="button small floorPlan" onclick={() => (removes = c.mac)}>{tr('network.block2')}<span class="viewer-only">: {c.name ?? c.mac}</span></button>{/if}{:else if b.can && rBlo.data?.state === 'ready'}<button class="button small floorPlan" onclick={() => unblock(b, () => void rBlo.load())}>{tr('network.unblock')}<span class="viewer-only">: {c.name ?? c.mac}</span></button>{/if}</td>{/if}
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/snippet}
    </Load>
    <Blocked r={rBlo} />
  </section>
  <section>
    {#if desc}<div class="head"><h2>{tr('network.drops')}</h2></div>{#key desc.p.port}<Discards port={desc.p.port} name={desc.a.name} />{/key}{/if}
    <div class="head"><h2>{tr('network.activity')}</h2></div>
    <Moves />
  </section>
</div>

{#if removes}{#key removes}<Block mac={removes} onClose={() => (removes = null)} />{/key}{/if}

<style>
  .aps { display: grid; grid-template-columns: repeat(auto-fit, minmax(15.5rem, 1fr)); gap: 1rem; margin-bottom: 3rem; }
  .ap { display: grid; gap: 0.5rem; padding: 1.2rem 1.3rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); corner-shape: bevel; background: linear-gradient(180deg, #111014, #0a0a0c); text-align: left; cursor: pointer; align-content: start; }
  .ap:hover { border-color: var(--deep); } .ap[aria-pressed='true'] { border-color: var(--metal); background: linear-gradient(180deg, #1a1813, #0c0b0b); }
  .height { display: flex; justify-content: space-between; align-items: baseline; gap: 1rem; } .height b { font: 400 1.15rem var(--headings); } .height .dim { font-size: 0.78rem; }
  .people { display: flex; align-items: baseline; gap: 0.7rem; } .people :global(.number) { font-size: 2.8rem; font-weight: 300; } .people .dim { font-size: 0.85rem; }
  .cal { font-size: 0.85rem; } .good { color: var(--ok); } .regular { color: var(--warning); } .bad { color: var(--down); } .no_clients, .no_signal { color: var(--t3); }
  .radio { display: grid; grid-template-columns: 3.6rem 1fr auto; gap: 0.1rem 0.7rem; padding-top: 0.6rem; border-top: 1px solid var(--edge); font-size: 0.82rem; color: var(--t2); } .off { color: var(--t3); }
  .radio > :first-child { color: var(--t1); } .radio > :nth-child(2) { grid-column: 2 / -1; text-align: right; }
  .use { grid-column: 1 / 3; align-self: center; height: 3px; background: var(--edge); overflow: hidden; } .use i { display: block; height: 100%; background: var(--metal); transform-origin: left; transition: transform 700ms var(--ease); } .use i.height { background: var(--warning); }
  .two { display: grid; grid-template-columns: minmax(0, 2.1fr) minmax(0, 1fr); gap: 3rem clamp(2rem, 4vw, 5rem); }
  .finder { position: relative; display: block; max-width: 24rem; margin-bottom: 1.2rem; } .finder :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .finder .field { padding-left: 2.6rem; } .signal { text-decoration: none; }
  small { display: block; color: var(--t3); }
  @media (max-width: 1080px) { .aps { grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); } .two { grid-template-columns: minmax(0, 1fr); } }
</style>
