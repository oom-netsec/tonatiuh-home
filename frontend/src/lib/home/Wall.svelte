<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import Letters from '#lib/motion/Letters.svelte';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { useDiagram, useDevices, useSummary, useSwitch } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { duration, dates, ago, moment, num, rate } from '#lib/format';
  import State from '#lib/components/State.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import { FLOORS } from './iso';
  import IsoHome from './IsoHome.svelte';
  const rEq = useDevices(), rD = useDiagram(), rR = useSummary(), rS = useSwitch();
  const rAps = use('aps', () => request(api.GET('/network/wifi/aps')), 'wifi');
  const rB = use('bambu', () => request(api.GET('/devices/bambu')), 'bambu');
  const rC = use('cameras', () => request(api.GET('/cameras')), 'inventory');
  const rH = use('health', () => request(api.GET('/operations/health')), 'health');
  const rT = use('provider', () => request(api.GET('/operations/provider')), 'provider');
  const worst = $derived(rH.data?.find((h) => h.level === 'problem'));
  const floor = (p: string | null) => FLOORS.find((x) => x.id === p)?.title;
  const r = $derived(live.summary ?? rR.data), net = $derived(live.internet ?? r?.internet), b = $derived(live.bambu ?? rB.data);
  const stateOf = (e: E['Device']) => live.states.get(e.id) ?? e.state;
  const bad = $derived((rEq.data ?? []).filter((e) => e.stage === 'in_use' && ['down', 'warning'].includes(stateOf(e))));
  const phrase = $derived(net?.online === false ? tr('home.noInternet') : !r ? tr('home.readingHouse') : r.problems ? tr('home.devicesNeedAttention', { n: r.problems }) : r.state === 'ok' ? tr('home.allClear') : tr('home.fewThingsCheck'));
  const low = $derived(rate(net?.downloadUsageBps));
  // The clock changes once a minute, right on the minute: nothing is drawn in between.
  let now = $state(new Date());
  $effect(() => { let t: ReturnType<typeof setTimeout>; const step = () => { now = new Date(); t = setTimeout(step, 60_000 - (Date.now() % 60_000) + 20); }; step(); return () => clearTimeout(t); });
  // Stale data on the wall is false data: «today» only if it is from today; the switch, with each reading and only if it answered.
  const date = $derived(`${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`);
  const today = $derived(rT.error ? undefined : rT.data?.days.find((d) => d.period === date)), sw = $derived(rS.error || rS.data?.error ? null : rS.data);
  $effect(() => { void date; refresh('provider'); });
  $effect(() => { const not = [live.al('traffic', () => refresh('switch')), live.al('internet', () => refresh('provider'))]; return () => not.forEach((f) => f()); });
  const day = dates({ weekday: 'long', day: 'numeric', month: 'long' });
</script>

<main class="wall">
  <div class="scene"><IsoHome devices={rEq.data ?? []} links={rD.data?.links} traffic={r?.traffic} {stateOf} noControls /></div>
  <section class="left">
    <p class="day">{day.format(now)}</p>
    <p class="hour" aria-label={tr('home.time')}><span class="min">{#each String(now.getHours()).padStart(2, '0') as c, i (i)}<NumberText v={Number(c)} />{/each}</span><span>:</span><span class="min">{#each String(now.getMinutes()).padStart(2, '0') as c, i (i)}<NumberText v={Number(c)} />{/each}</span></p>
    <h1><Letters text={phrase} /></h1>
    <dl class="figures">
      <div class="largest"><dt>{tr('home.download')}</dt><dd><NumberText v={low.v} d={low.d} u={low.u} metal /></dd></div>
      <div><dt>{tr('home.internet')}</dt><dd class:down-t={net?.online === false}>{net ? (net.online ? tr('home.ok') : net.online === false ? tr('home.down') : tr('common.noData3')) : '—'}{#if today}<small>{tr('home.today', { availability: num(today.availability, 2) })}</small>{/if}</dd></div>
      <div><dt>{tr('home.latency')}</dt><dd><NumberText v={net?.latencyMs} u="ms" /></dd></div>
      <div><dt>{tr('home.wiFi')}</dt><dd><NumberText v={r?.clients} /></dd></div>
      <div><dt>{tr('home.newToday')}</dt><dd><NumberText v={r?.unknownToday} /></dd></div>
      <div><dt>{tr('home.switch')}</dt><dd><NumberText v={sw?.temperature} u="°C" /></dd></div>
      <div><dt>{tr('home.cpu')}</dt><dd><NumberText v={sw?.cpu} u="%" /></dd></div>
      <div><dt>{tr('home.poe')}</dt><dd><NumberText v={sw?.poeUsedW} d={1} u="W" /></dd></div>
    </dl>
  </section>
  <section class="side">
    <div><h2>{tr('home.needsAttention')}</h2>{#if worst}<p class="worst">{worst.name ?? worst.object}: {worst.what}</p>{/if}<ul>{#each [...bad].sort((a, b) => (stateOf(a) === 'down' ? 0 : 1) - (stateOf(b) === 'down' ? 0 : 1)).slice(0, 3) as e (e.id)}<li><State e={stateOf(e)} text={false} /><span class="grows">{e.name}</span><span class="dim">{ago(live.sinceOf(e))}</span></li>{:else}<li class="dim">{rH.data?.length ? tr('home.nothingDown', { count: tr('home.thingsCheck', { n: rH.data.filter((h) => h.level === 'review').length }) }) : tr('home.nothing')}</li>{/each}</ul></div>
    <div><h2>{tr('home.home')}</h2><ul>{#each r?.presence ?? [] as p (p.device)}<li><Icon n={p.atHome ? 'home' : 'logout'} /><span class="grows">{p.name}</span><span class="dim">{p.atHome ? (floor(p.floor) ?? p.where) : tr('home.away')}</span></li>{/each}</ul></div>
    {#if rAps.data}<div><h2>{tr('home.wiFi2')}</h2><ul class="aps">{#each rAps.data as a, ai (ai)}<li><span class="grows">{a.name}</span><NumberText v={a.clients} /></li>{/each}</ul></div>{/if}
    {#if b?.online && b.progress != null && b.remainingS}<div><h2>{tr('home.printing')}</h2><p class="print"><span class="grows">{b.task}</span><NumberText v={b.progress} u="%" /></p><i class="line"><b data-grows="x" style:transform="scaleX({b.progress / 100})"></b></i><p class="dim">{tr('home.missing', { remainingS: duration(b.remainingS / 60) })}</p></div>{/if}
    <p class="dim footer">{#if rC.data}{tr('home.camerasLive', { count: num(rC.data.filter((c) => c.state === 'ok' && (live.states.get(c.device) ?? 'ok') === 'ok').length /* the state is per channel; the live one, for the whole device (a DVR): the worse one wins */), count2: num(rC.data.length) })}{/if}{r?.lastOutage ? tr('home.lastIncident', { title: r.lastOutage.title.toLowerCase(), start: moment(r.lastOutage.start) }) : r ? tr('home.noOutages') : ''}{#if !live.connected}<span class="warning-t"> {tr('home.noLiveData')}</span>{/if}</p>
  </section>
</main>

<style>
  .wall { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) minmax(0, 1fr); height: 100dvh; padding: clamp(1.4rem, 4vh, 4rem) clamp(1.4rem, 3.4vw, 5rem); font-size: 1.12rem; isolation: isolate; overflow: hidden; }
  .wall::before { content: ''; position: absolute; z-index: -1; inset: -6% 8%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.4; }
  .scene { position: absolute; inset: 3vh 27vw 3vh 20vw; pointer-events: none; }
  .left, .side { position: relative; z-index: 1; }
  .left { grid-column: 1; align-self: stretch; display: flex; flex-direction: column; } .day { margin: 0; color: var(--t2); } .day::first-letter { text-transform: uppercase; }
  .hour { display: flex; margin: 0; font: 200 clamp(4.6rem, 8.4vw, 13rem)/1 var(--headings); letter-spacing: -0.03em; } .hour > span:not(.min) { color: var(--deep); margin: 0 0.04em; } .min { display: flex; }
  .hour :global(.figures), .hour :global(.gap) { line-height: 1.2; }
  h1 { margin-top: clamp(1rem, 4vh, 3rem); max-width: 12ch; font-size: clamp(1.8rem, 2.7vw, 4rem); }
  .figures { display: grid; grid-template-columns: repeat(2, auto); justify-content: start; gap: 1.2rem 3rem; margin: auto 0 0; } dt { font-size: 0.95rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 2.1rem; line-height: 1.2; } .largest { grid-column: 1 / -1; } .largest dd { font-size: 4.4rem; font-weight: 300; line-height: 1.1; }
  .side { grid-column: 3; align-self: end; display: grid; gap: 1.7rem; } h2 { margin-bottom: 0.3rem; padding-bottom: 0.45rem; border-bottom: 1px solid var(--edge-strong); font-size: 1.15rem; } li { display: flex; align-items: center; gap: 0.8rem; min-height: 2.7rem; border-bottom: 1px solid var(--edge); } li .dim { font-size: 0.92rem; } .aps { display: grid; grid-template-columns: 1fr 1fr; column-gap: 1.6rem; } .print { display: flex; gap: 1rem; align-items: baseline; margin: 0.5rem 0; font-size: 1.15rem; } .line { display: block; height: 3px; background: var(--edge); overflow: hidden; margin-bottom: 0.5rem; } .line b { display: block; height: 100%; background: var(--metal); transform-origin: left; } .footer { margin: 0; font-size: 0.92rem; } .worst { margin: 0.4rem 0; color: var(--down); font-size: 0.98rem; } dd small { align-self: end; margin: 0 0 0.35rem 0.6rem; color: var(--t2); font-size: 0.85rem; white-space: nowrap; }
  @media (max-aspect-ratio: 11/10) { .wall { display: block; height: auto; min-height: 100dvh; } .scene { position: relative; inset: auto; height: 100vw; margin: 1.5rem 0; } .left { display: block; } .figures { margin-top: 1.5rem; grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr)); } .wall { display: flex; flex-direction: column; } .left { order: 0; } .scene { order: 1; } .side { order: 2; } }
</style>
