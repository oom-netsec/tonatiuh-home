<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { useDiagram, useDevices, useSummary } from '#lib/state/readings';
  import { use } from '#lib/state/resource.svelte';
  import { api, request } from '#lib/api/client';
  import Letters from '#lib/motion/Letters.svelte';
  import { live } from '#lib/state/live.svelte';
  import type { E } from '#lib/api/client';
  import { bps, duration, ago, moment, rate, type } from '#lib/format';
  import { goto } from '$app/navigation';
  import { session } from '#lib/state/session.svelte';
  import { panelPath, shouldOpen, usePanels } from '#lib/state/panels';
  import Strip from '#lib/panels/Strip.svelte';
  import Home from '#lib/home/Home.svelte';
  import State from '#lib/components/State.svelte';
  import Ip from '#lib/components/Ip.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { macDetail } from '#lib/network/wifiClientDetail';
  import NumberText from '#lib/components/Number.svelte';
  import OnYourNetwork from '#lib/devices/OnYourNetwork.svelte';

  const rP = usePanels();
  // The one the person marked, once on entering.
  $effect(() => { const a = rP.data?.opens, u = session.data?.user; if (!rP.data || !u || !shouldOpen(u)) return; if (a && rP.data.panels.some((p) => p.id === a)) void goto(panelPath(a), { replaceState: true }); });
  const rDevices = useDevices(), rDiagram = useDiagram(), rSummary = useSummary();
  const rWifi = use('clients', () => request(api.GET('/network/wifi/clients')), 'wifi'); // the card's MAC, with the same rule as Devices
  const r = $derived(live.summary ?? rSummary.data);
  const net = $derived(live.internet ?? r?.internet ?? null);
  const devices = $derived(rDevices.data ?? []);
  const stateOf = (e: E['Device']) => live.states.get(e.id) ?? e.state;
  const bad = $derived(devices.filter((e) => e.stage === 'in_use' && ['down', 'warning'].includes(stateOf(e))).sort((a, b) => (stateOf(a) === 'down' ? 0 : 1) - (stateOf(b) === 'down' ? 0 : 1)));
  const online = $derived(r?.devices.filter((e) => e.state === 'ok').length ?? null);
  const phrase = $derived(!r ? tr('home.house') : net?.online === false ? tr('home.noInternet') : r.problems ? tr('home.devicesNeedAttention', { n: r.problems }) : r.state === 'ok' ? tr('home.allClear') : tr('home.fewThingsCheck'));
  const low = $derived(rate(net?.downloadUsageBps)), up = $derived(rate(net?.uploadUsageBps));

  let floor = $state<string | null>(null), chosen = $state<string | null>(null);
  const sel = $derived(devices.find((e) => e.id === chosen));
  const macSel = $derived(sel ? macDetail(sel, rWifi.data ?? []) : null);
  const selTraffic = $derived.by(() => { const l = rDiagram.data?.links.find((x) => x.a.device === chosen || (x.b.device === chosen && x.b.port)); return l ? r?.traffic.find((t) => t.link === l.id) : undefined; });
</script>

<!-- Empty inventory (new install): the home page is what is seen on the network. -->
{#if rDevices.data?.length === 0}
<OnYourNetwork />
{:else}
<Strip />
<section class="cover" class:with-strip={!!rP.data?.panels.length} aria-label={tr('home.house')}>
  <div class="scene"><Home {devices} links={rDiagram.data?.links} traffic={r?.traffic} {stateOf} bind:floor bind:chosen /></div>

  <div class="said" class:separate={floor}>
    <h1><Letters text={phrase} /></h1>
    <p class="dim">{#if r}{tr('home.line', { online, count: r.devices.length, toReview: tr('home.thingsCheck', { n: r.toReview }) })}{:else if rSummary.error}{rSummary.error.message}. <button class="link" onclick={rSummary.load}>{tr('home.retry')}</button>{:else}{tr('home.loading')}{/if}</p>
    <div class="largest-number">
      <span class="footer">{tr('home.downloadNow')}</span>
      <NumberText v={low.v} d={low.d} u={low.u} metal />
    </div>
    <dl class="figures">
      <div><dt>{tr('home.upload')}</dt><dd><NumberText v={up.v} d={up.d} u={up.u} /></dd></div>
      <div><dt>{tr('home.latency')}</dt><dd><NumberText v={net?.latencyMs} u="ms" /></dd></div>
      <div><dt>{tr('home.wiFi')}</dt><dd><NumberText v={r?.clients} /></dd></div>
      <div><dt>{tr('home.newToday')}</dt><dd><NumberText v={r?.unknownToday} /></dd></div>
    </dl>
  </div>

  <aside class="side">
    {#if sel}
      <div class="card-selected arrives">
        <div class="row between"><h2>{sel.name}</h2><button class="button floorPlan icon small" aria-label={tr('home.closeCard')} onclick={() => (chosen = null)}><Icon n="close" t={18} /></button></div>
        <hr class="horizon" />
        <dl class="data">
          <div><dt>{type(sel.type)}</dt><dd><State e={stateOf(sel)} /></dd></div>
          <div><dt>{tr('home.address')}</dt><dd><Ip interfaces={sel.interfaces} /></dd></div>
          <div><dt>{tr('home.connected')}</dt><dd>{sel.interfaces[0]?.where ?? tr('home.noData')}</dd></div>
          {#if selTraffic}<div><dt>{tr('home.traffic')}</dt><dd class="nums">{bps(selTraffic.inBps)} / {bps(selTraffic.outBps)}</dd></div>{/if}
          <div><dt>{tr('home.seen')}</dt><dd>{ago(sel.interfaces[0]?.view)}</dd></div>
        </dl>
        <a class="button main" href="/devices/{sel.id}">{tr('home.openDevicePage')}</a>
        {#if macSel}<button class="button" onclick={() => (ui.wifiClientDetail = { mac: macSel!, name: sel.name })}><Icon n="ap" t={18} /> {tr('common.wiFiDetails')}</button>{/if}
      </div>
    {:else}
      <div class="group">
        <h2>{tr('home.needsAttention')}</h2>
        <ul>
          {#each bad.slice(0, 4) as e (e.id)}
            <li><button class="line" onclick={() => (chosen = e.id)}><State e={stateOf(e)} text={false} /><span class="grows">{e.name}</span><span class="dim">{ago(live.sinceOf(e)).replace('hace ', '')}</span></button></li>
          {:else}<li class="dim line">{tr('home.nothingNeedsAttention')}</li>{/each}
        </ul>
      </div>
      <div class="group">
        <h2>{tr('home.home')}</h2>
        <ul>
          {#each r?.presence ?? [] as p (p.device)}
            <li class="line"><Icon n={p.atHome ? 'home' : 'logout'} t={16} /><span class="grows">{p.name}</span><span class="dim">{p.atHome ? p.where : p.view ? tr('home.outsideSince', { duration: duration((Date.now() - new Date(p.view).getTime()) / 60000) }) : tr('home.awayNeverSeen')}</span></li>
          {:else}<li class="dim line">{tr('home.noPresenceShow')}</li>{/each}
        </ul>
      </div>
      {#if r?.lastOutage}
        <div class="group">
          <h2>{tr('home.lastIncident2')}</h2>
          <a class="line" href="/operations/incidents"><Icon n="clock" t={16} /><span class="grows dos-l" title={r.lastOutage.title}>{r.lastOutage.title}</span><span class="dim">{moment(r.lastOutage.start)}</span></a>
        </div>
      {/if}
    {/if}
  </aside>
</section>

{/if}
<style>
  .cover { position: relative; display: grid; grid-template-columns: minmax(min(19rem, 26vw), 1fr) minmax(0, 2.3fr) minmax(17rem, 1fr); min-height: calc(100dvh - 4.5rem - 2rem); margin-bottom: -4rem; isolation: isolate; }
  .cover::before { content: ''; position: absolute; z-index: -1; left: 50%; top: 46%; width: 96%; height: 108%; translate: -50% -50%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.34; pointer-events: none; }
  .said { position: relative; z-index: 1; grid-column: 1; grid-row: 1; align-self: start; padding-top: clamp(2rem, 7vh, 5.5rem); pointer-events: none; transition: opacity 500ms var(--ease); }
  .with-strip { min-height: calc(100dvh - 4.5rem - 2rem - 2.75rem); }
  .separate { opacity: 0; }
  .said .link { pointer-events: auto; }
  .said h1 { max-width: 11ch; margin-bottom: 0.9rem; }
  .largest-number { margin-top: clamp(1.6rem, 6vh, 4.5rem); display: grid; }
  .largest-number .footer, dt { color: var(--t2); font-size: 0.85rem; }
  .largest-number :global(.number) { font-size: clamp(3.6rem, 5.4vw, 7rem); font-weight: 300; letter-spacing: -0.03em; }
  .largest-number :global(.unit) { font-size: 1.1rem; }
  .figures { display: grid; grid-template-columns: repeat(2, auto); justify-content: start; gap: 1.1rem 2.6rem; margin: clamp(1rem, 3vh, 2rem) 0 0; }
  dd { margin: 0; } .figures dd { font-size: 1.65rem; line-height: 1.2; font-weight: 400; }
  .scene { grid-column: 1 / -1; grid-row: 1; position: relative; min-height: 0; padding: 1rem 0; margin: 0 clamp(17rem, 21.6vw, 26rem) 0 clamp(13rem, 17vw, 24rem); }
  .side { grid-column: 3; grid-row: 1; align-self: end; justify-self: end; width: 100%; max-width: 26rem; display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.9rem; padding-bottom: 2rem; z-index: 2; }
  .group h2, .card-selected h2 { font-size: 1.02rem; font-weight: 500; }
  .group h2 { margin-bottom: 0.35rem; padding-bottom: 0.5rem; border-bottom: 1px solid var(--edge-strong); }
  .line { display: flex; align-items: center; gap: 0.75rem; width: 100%; min-height: 2.6rem; border: 0; border-bottom: 1px solid var(--edge); background: none; padding: 0; text-align: left; text-decoration: none; font-size: 0.9rem; }
  button.line, a.line { cursor: pointer; } button.line:hover, a.line:hover { color: var(--light); border-color: var(--deep); }
  .line .dim { font-size: 0.82rem; white-space: nowrap; }
  .line .grows { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .line .dos-l { white-space: normal; text-wrap: pretty; line-height: 1.35; padding: 0.5rem 0; }
  .card-selected { display: grid; gap: 0.9rem; padding: 1.4rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); background: #0b0b0e; }
  .data { display: grid; margin: 0; } .data div { display: flex; justify-content: space-between; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--edge); font-size: 0.9rem; }

  @media (max-width: 1080px) {
    .cover { grid-template-columns: 1fr 1fr; grid-template-rows: auto auto auto; gap: 0 2rem; margin-bottom: 0; }
    .cover::before { top: 40%; }
    .said { grid-column: 1 / -1; display: grid; grid-template-columns: auto 1fr; gap: 0 3rem; align-items: end; padding-top: 2rem; }
    .said h1, .said > p { grid-column: 1; } .said h1 { max-width: none; } .said > p { margin: 0; align-self: start; }
    .largest-number { grid-column: 2; grid-row: 1 / 3; justify-self: end; margin: 0; text-align: right; justify-items: end; }
    .largest-number :global(.number) { font-size: 4.4rem; }
    .figures { grid-column: 1 / -1; grid-template-columns: repeat(4, auto); justify-content: space-between; width: 100%; padding: 1rem 0; margin: 1rem 0 0; border-top: 1px solid var(--edge); }
    .separate { opacity: 1; }
    .scene { grid-row: 2; margin: 0; height: min(58rem, 112vw, max(34rem, 100dvh - 22.5rem)); padding: 0; }
    .side { grid-column: 1 / -1; grid-row: 3; max-width: none; grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr)); gap: 1.4rem 2.2rem; padding: 1.5rem 0; align-items: start; }
  }
  @media (max-width: 1080px) and (orientation: landscape) { .scene { height: 78vh; } }
  @media (max-width: 620px) {
    .said { display: block; padding-top: 1.5rem; }
    .largest-number { margin-top: 1.1rem; justify-self: start; justify-items: start; text-align: left; } .largest-number :global(.number) { font-size: 3.6rem; }
    .figures { grid-template-columns: repeat(2, 1fr); gap: 0.9rem; } .figures dd { font-size: 1.45rem; }
    .scene { height: 116vw; margin: 0 calc(var(--gutter) * -0.6); }
  }
</style>
