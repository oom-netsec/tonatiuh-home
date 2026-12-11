<script lang="ts">
  // A MAC's Wi-Fi card, like the 9800's «Client Details»: how it is now, through where, the quality and its history.
  // Opened from the map, Devices or Wi-Fi with `ui.wifiClientDetail`. What the core doesn't give (or doesn't give the wall) is not shown.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { ui } from '#lib/state/ui.svelte';
  import { session } from '#lib/state/session.svelte';
  import { bps, shortDate, ago, hour, moment, speed } from '#lib/format';
  import Dialog from '#lib/components/Dialog.svelte';
  import Skeleton from '#lib/components/Skeleton.svelte';
  import Chart from '#lib/components/Chart.svelte';
  import { signalSeries } from './wifiClientDetail';

  const HOURS = 24;
  let f = $state.raw<E['WifiClientDetail'] | null>(null), error = $state('');
  $effect(() => {
    const p = ui.wifiClientDetail;
    f = null; error = '';
    if (!p) return;
    let worth = true;
    request(api.GET('/network/wifi/clients/{mac}', { params: { path: { mac: p.mac }, query: { hours: HOURS } } }))
      .then((x) => { if (worth) f = x; })
      .catch((x) => { if (worth) error = x instanceof Failure ? x.message : tr('common.somethingWentWrong2'); });
    return () => { worth = false; };
  });
  const who = $derived(f?.name ?? ui.wifiClientDetail?.name ?? ui.wifiClientDetail?.mac ?? '');
  const title = $derived(tr('common.wiFiDetails2', { name: who }));
  // The wall only sees /wall: the links are for whoever can open those pages.
  const deviceOpens = $derived(session.role !== 'wall' && session.can('device')), opensMac = $derived(session.role !== 'wall' && session.can('macRecord'));
  /** The history in the order it happened, with day and time. */
  const dyh = (c: string) => `${shortDate(c)}, ${hour(c)}`; // always with the day: «today» can't be guessed in a 24 h history
  const events = (h: E['WifiHistory']) => [
    ...h.apChanges.map((x) => ({ t: x.when, class: '', text: tr('common.apChangeWf', { when: dyh(x.when), from: x.from, to: x.to }) })),
    ...h.disconnections.map((x) => ({ t: x.since, class: 'warning-t', text: tr('common.disconnectedWf', { since: dyh(x.since), until: dyh(x.until) }) })),
    ...h.gaps.map((x) => ({ t: x.since, class: 'dim', text: tr('common.noDataControllerDid', { since: dyh(x.since), until: dyh(x.until) }) })),
  ].sort((a, b) => Date.parse(a.t) - Date.parse(b.t));
  const CAL = { good: () => tr('common.good'), regular: () => tr('common.fair'), bad: () => tr('common.poor') } as const;
  const cal = (n: E['WifiQuality']['level'] | undefined) => (n ? CAL[n]() : tr('common.noData3'));
  const CONNECTION = { wifi: () => tr('common.controllerWiFi'), tplink: () => tr('common.viaTpLink'), cable: () => tr('common.cable'), none: () => tr('common.notSeenNow') } as const;
  const rows = (a: E['WifiState']): [string, string][] => [
    [tr('common.network'), a.ssid ?? tr('common.noData3')], [tr('common.accessPoint'), a.ap], [tr('common.bandChannel'), [a.band, a.channel ? tr('common.channel', { channel: a.channel }) : null].filter(Boolean).join(', ') || tr('common.noData3')],
    [tr('common.signalRssi'), a.rssi == null ? tr('common.noData3') : `${a.rssi} dBm`], [tr('common.snr'), a.snr == null ? tr('common.noData3') : `${a.snr} dB`], [tr('common.rate'), speed(a.mbps) ?? tr('common.noData3')],
    ...(a.ip ? [[tr('common.ip'), a.ip] as [string, string]] : []), [tr('common.connected'), a.connectedSince ? `${moment(a.connectedSince)} (${ago(a.connectedSince)})` : tr('common.noData3')],
    ...(a.protocol ? [[tr('common.protocol'), a.protocol] as [string, string]] : []), ...(a.streams ? [[tr('common.spatialStreams'), String(a.streams)] as [string, string]] : []),
    ...(a.vlan ? [[tr('common.vlan'), String(a.vlan)] as [string, string]] : []), ...(a.authentication ? [[tr('common.authentication'), a.authentication] as [string, string]] : []),
  ];
</script>

<Dialog open={!!ui.wifiClientDetail} {title} onClose={() => (ui.wifiClientDetail = null)} width="42rem">
  <p role="status" class="viewer-only">{f ? tr('common.wiFiDetailsReady', { name: who }) : error ? '' : tr('common.readingWiFiDetails')}</p>
  {#if error}<p class="warning-t" role="alert">{error}</p>
  {:else if !f}<Skeleton shape="lines" rows={5} />
  {:else}
    <p class="dim connection">{CONNECTION[f.connection]()} · <span class="mono">{f.mac}</span></p>
    {#if f.now}{@const a = f.now}
      <dl class="data">{#each rows(a) as [k, v] (k)}<div><dt>{k}</dt><dd>{v}</dd></div>{/each}</dl>
      {#if a.quality.level || a.quality.byRssi || a.quality.bySnr}<section aria-labelledby="wf-cal" class="cal {a.quality.level ?? ''}"><h3 id="wf-cal">{tr('common.quality')}</h3>
        <p><b>{cal(a.quality.level)}</b>. {tr('common.signalRssiSnrWorse', { rssi: cal(a.quality.byRssi).toLowerCase(), snr: cal(a.quality.bySnr).toLowerCase() })}</p>
      </section>{/if}<!-- 1.19: the TP-Link gives no signal: an empty quality is not painted -->
    {/if}
    {#if f.tplink}{@const t = f.tplink}
      <dl class="data">
        <div><dt>{tr('common.accessPoint')}</dt><dd>{tr('common.viaTpLink')}{#if t.guest} · {tr('common.guests')}{/if}</dd></div>
        <div><dt>{tr('common.bandChannel')}</dt><dd>{t.wired ? tr('common.cableTpLink') : (t.band ?? tr('common.noData3'))}</dd></div>
        <div><dt>{tr('common.signalRssi')}</dt><dd>{t.rssi == null ? (t.note ?? tr('common.noData3')) : `${t.rssi} dBm`}</dd></div>
        <div><dt>{tr('common.traffic')}</dt><dd>{tr('common.downUp', { low: bps(t.downloadBps), up: bps(t.uploadBps) })}</dd></div>
        {#if t.ip}<div><dt>{tr('common.ip')}</dt><dd>{t.ip}</dd></div>{/if}
        {#if t.name}<div><dt>{tr('common.nameTpLink')}</dt><dd>{t.name}</dd></div>{/if}
      </dl>
      <p class="dim">{tr('common.readWf', { ago: ago(t.read) })}</p>
    {/if}
    {#if f.history}{@const h = f.history}
      <section aria-labelledby="wf-his"><h3 id="wf-his">{tr('common.history')} <span class="dim">{tr('common.lastWf', { hours: HOURS })}</span></h3>
        <ul class="events">
          {#each events(h) as x, i (i)}<li class={x.class}>{x.text}</li>{:else}<li class="dim">{tr('common.noAccessPointChanges')}</li>{/each}
        </ul>
        {#if h.signal.length}
          <Chart series={[{ name: 'RSSI', series: signalSeries(h, 'rssi', 'dBm') }]} range={[-90, -30]} guides={[-67, -75]} decimals={0} height={8} />
          <Chart series={[{ name: 'SNR', series: signalSeries(h, 'snr', 'dB') }]} range={[0, 50]} guides={[25, 15]} decimals={0} height={8} />
        {/if}
      </section>
    {/if}
    <div class="dialog-footer">
      {#if f.device && deviceOpens}<a class="button" href="/devices/{f.device}" onclick={() => (ui.wifiClientDetail = null)}>{tr('common.openDevice')}</a>{/if}
      {#if opensMac}<a class="button" href="/network/record/{f.mac}" onclick={() => (ui.wifiClientDetail = null)}>{tr('common.fullMacHistory')}</a>{/if}
      <button class="button main" onclick={() => (ui.wifiClientDetail = null)}>{tr('common.close')}</button>
    </div>
  {/if}
</Dialog>

<style>
  .connection { margin: 0 0 1rem; overflow-wrap: anywhere; }
  .data { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr)); gap: 0.7rem 1.4rem; margin: 0 0 1.2rem; }
  dt { font-size: 0.8rem; color: var(--t2); } dd { margin: 0; overflow-wrap: anywhere; }
  section { margin: 0 0 1.2rem; } h3 { font-size: 1rem; margin: 0 0 0.5rem; } h3 .dim { font-weight: 400; font-size: 0.85rem; }
  .cal { padding: 0.6rem 0.9rem; border-left: 2px solid var(--metal); background: var(--veil); } .cal p { margin: 0; } .cal.bad { border-color: var(--down); } .cal.regular { border-color: var(--warning); }
  .events { margin: 0 0 1rem; padding: 0; list-style: none; display: grid; gap: 0.35rem; }
</style>
