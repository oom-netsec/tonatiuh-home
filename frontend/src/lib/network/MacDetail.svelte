<script lang="ts">
  import { canBlock } from './wifiClientDetail';
  // Un cliente o una MAC sin alta: dónde está, su señal de 24 h, lo que ha hecho y su historia.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import Letters from '#lib/motion/Letters.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { channelBand, ago, ipUtil, noValue, speed } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Signal from '#lib/components/Signal.svelte';
  import HistoryView from '#lib/devices/History.svelte';
  import Block from './Block.svelte';
  import Moves from './Moves.svelte';
  let props: { mac: string } = $props();
  const mac = untrack(() => props.mac);
  const eq = useDevices();
  let blocks = $state(false);
  const rCli = use('clients', () => request(api.GET('/network/wifi/clients')), 'wifi');
  // sin señal guardada (va por cable, o nunca estuvo en el Wi-Fi) no hay gráfica: no es un error
  const rSignal = use<E['Series'] | { points: [] }>(`rssi:${mac}`, async () => { try { return await request(api.GET('/operations/metrics/{key}', { params: { path: { key: `wifi.${mac}.rssi` }, query: { hours: 24 } } })); } catch (f) { if (f instanceof Failure && f.state === 404) return { points: [] }; throw f; } }, 'wifi');
  const rExp = use(`expediente-mac:${mac}`, () => request(api.GET('/network/record/{mac}', { params: { path: { mac }, query: { days: 7 } } })), 'wifi');
  const e = $derived(eq.data?.find((x) => x.interfaces.some((i) => i.mac === mac)));
  const c = $derived(rCli.data?.find((x) => x.mac === mac));
</script>

<header>
  <a class="link round" href="/network/wifi">{tr('network.wiFi')}</a>
  <div class="row between">
    <div><h1><Letters text={e?.name ?? c?.name ?? tr('network.unidentified')} /></h1><p class="mono dim">{mac}</p></div>
    <div class="row">{#if e}<a class="button" href="/devices/{e.id}">{tr('network.openPage')}</a>{:else if eq.data && session.can('createDevice')}<a class="button main" href="/devices/new?mac={mac}"><Icon n="more" t={18} /> {tr('network.add')}</a>{/if}{#if session.can('changeWifiBlock') && canBlock(mac, rCli.data ?? [])}<button class="button" onclick={() => (blocks = true)}><Icon n="lock" t={18} /> {tr('network.blockWiFi')}</button>{/if}</div>
  </div>
  <hr class="horizon" />
</header>
<div class="cols">
  <section>
    <h2>{tr('network.now')}</h2>
    <Load r={rCli} isEmpty={() => !c} empty={tr('network.notWiFiRight')}>{#snippet children()}{#if c}
      <dl class="data">
        <div><dt>{tr('network.accessPoint')}</dt><dd>{c.ap}</dd></div><div><dt>{tr('network.signal')}</dt><dd><Signal rssi={c.rssi} quality={c.quality} /></dd></div><div><dt>{tr('network.noise')}</dt><dd>{c.snr === null ? noValue() : `SNR ${c.snr}`}</dd></div><div><dt>{tr('network.network')}</dt><dd>{c.ssid ?? noValue()}</dd></div>
        <div><dt>{tr('network.band')}</dt><dd>{channelBand(c)}</dd></div><div><dt>{tr('network.speed')}</dt><dd>{speed(c.mbps) ?? noValue()}</dd></div><div><dt>{tr('network.address')}</dt><dd class="mono">{ipUtil(c.ip) ?? tr('network.noIp')}</dd></div><div><dt>{tr('network.connected')}</dt><dd>{ago(c.since)}</dd></div>
      </dl>
    {/if}{/snippet}</Load>
    <h2>{tr('network.activity')}</h2>
    <Moves object={mac} limit={20} empty={tr('network.hasntJoinedLeftStored')} />
  </section>
  <section>
    <div class="head"><h2>{tr('network.signal')}</h2><p>{tr('network.last24Hours')}</p></div>
    <Load r={rSignal} empty={tr('network.noStoredSignal')} isEmpty={(s) => !s.points.length}>{#snippet children(s)}<Chart series={[{ name: tr('network.signal'), series: s as E['Series'] }]} range={[-90, -30]} guides={[-67, -75]} decimals={0} height={12} /><p class="dim footer">{tr('network.good67DbmFair')}</p>{/snippet}</Load>
    <div class="head"><h2>{tr('network.history')}</h2><p>{tr('network.last7Days')}</p></div>
    <Load r={rExp}>{#snippet children(x)}<HistoryView {x} />{/snippet}</Load>
  </section>
</div>

{#if blocks}<Block {mac} onClose={() => (blocks = false)} />{/if}

<style>
  header { padding: clamp(1.2rem, 3vh, 2.4rem) 0 2rem; } .round { display: inline-block; margin-bottom: 1.2rem; } header p { margin: 0.4rem 0 1.6rem; }
  .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); gap: 2.6rem clamp(2rem, 5vw, 5.5rem); } h2 { margin: 0 0 0.6rem; } .data { margin: 0 0 2.4rem; }
  .data div { display: grid; grid-template-columns: 8rem 1fr; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; } .head { margin-top: 0.6rem; } .footer { font-size: 0.82rem; margin-bottom: 2.6rem; }
  @media (max-width: 980px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
