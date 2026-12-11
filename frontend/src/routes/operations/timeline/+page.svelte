<script lang="ts">
  // Time machine: the slider moves the switch front, the floor plan, the clients and the figures together.
  import { tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices, useSwitch } from '#lib/state/readings';
  import { bps, date, dates, moment, sum, rate } from '#lib/format';
  import { FLOORS } from '#lib/home/iso';
  import { value } from '#lib/language/values';
  import Rings from '#lib/home/Rings.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Signal from '#lib/components/Signal.svelte';
  import Title from '#lib/components/Title.svelte';
  import Front from '#lib/network/Front.svelte';

  const WEEK = 7 * 864e5, STEP = 6e5;
  const now = Date.now();
  const initial = new Date(page.url.searchParams.get('t') ?? now).getTime();
  let t = $state(Math.max(now - WEEK, Math.min(now, Number.isNaN(initial) ? now : initial)));
  let snapshot = $state.raw<E['Snapshot'] | null>(null), error = $state(''), floor = $state((FLOORS[0]?.id ?? '')), chosen = $state<string | null>(null);
  const sw = useSwitch(), eq = useDevices();
  const map = use('map', () => request(api.GET('/network/wifi/map')), 'wifi');
  const inc = use('incidents:7', () => request(api.GET('/operations/incidents', { params: { query: { days: 7 } } })));
  let turn = 0, wait: ReturnType<typeof setTimeout>;
  $effect(() => {
    const when = new Date(t).toISOString(), mine = ++turn;
    clearTimeout(wait);
    wait = setTimeout(async () => {
      try { const f = await request(api.GET('/operations/snapshot', { params: { query: { when } } })); if (mine === turn) { snapshot = f; error = ''; } } catch (x) { if (mine === turn) { snapshot = null; error = x instanceof Failure ? x.message : tr('operations.somethingWentWrong'); } } // the previous one isn't from this date
    }, 140);
  });
  const go = (d: number) => (t = Math.max(now - WEEK, Math.min(now, t + d)));
  /** Ports at that moment in the front's shape; what the snapshot doesn't keep stays empty, not made up. */
  const ports = $derived((snapshot?.ports ?? []).map((p): E['Port'] => ({ ...(sw.data?.ports.find((x) => x.port === p.port) ?? {} as E['Port']), port: p.port, description: p.description, state: p.state as E['Port']['state'], mbps: p.mbps, inBps: p.inBps, outBps: p.outBps, poe: null, slow: false, errors: null, discards: null })));
  const total = $derived(rate(sum(ports.map((p) => p.inBps))));
  const x = (c: string | number) => ((new Date(c).getTime() - (now - WEEK)) / WEEK) * 100;
  const days = Array.from({ length: 8 }, (_, i) => { const d = new Date(now - WEEK + i * 864e5); d.setHours(0, 0, 0, 0); return d.getTime(); }).filter((d) => d > now - WEEK && d < now);
  const nDay = dates({ weekday: 'short', day: 'numeric' });
</script>

<Title title={tr('operations.timeline')} />
<div class="clock">
  <p class="when" aria-live="polite">{date(t)}{#if now - t < STEP}<span class="chip">{tr('operations.now')}</span>{/if}</p>
  <dl><div><dt>{tr('operations.clients')}</dt><dd><NumberText v={snapshot?.wifiSince ? snapshot.clients.length : null} metal /></dd></div><div><dt>{tr('operations.portsUp')}</dt><dd><NumberText v={snapshot ? ports.filter((p) => p.state === 'up').length : null} metal /></dd></div><div><dt>{tr('operations.throughput')}</dt><dd><NumberText v={total.v} d={total.d} u={total.u} metal /></dd></div></dl>
</div>
<div class="bar">
  <div class="rail" aria-hidden="true">
    {#each inc.data ?? [] as i (i.id)}<button tabindex="-1" class="inc" style:left="{x(i.start)}%" style:width="max(3px, {Math.max(0, x(i.end ?? now) - x(i.start))}%)" title="{i.title}, {moment(i.start)}" onclick={() => (t = new Date(i.start).getTime() + 6e4)}></button>{/each}
    {#each days as d (d)}<span class="day" style:left="{x(d)}%">{x(d) < 93 ? nDay.format(d).replace('.', '') : ''}</span>{/each}
  </div>
  <input type="range" min={now - WEEK} max={now} step={6e4} bind:value={t} aria-label={tr('operations.moment')} aria-valuetext={date(t)} />
  <div class="row hops">
    {#each [[-864e5, tr('operations.n1Day')], [-36e5, '−1 h'], [-STEP, '−10 min'], [-6e4, '−1 min'], [6e4, '+1 min'], [STEP, '+10 min'], [36e5, '+1 h'], [864e5, tr('operations.n1Day2')]] as [d, n] (n)}<button class="button small" onclick={() => go(d as number)}>{n}</button>{/each}
    <button class="button small" onclick={() => (t = now)}>{tr('operations.now')}</button>
    {#if error}<span class="warning-t row"><Icon n="warning" t={16} /> {error}</span>{/if}
    {#if snapshot}<span class="dim">{snapshot.wifiSince ? tr('operations.wiFiData', { wifiSince: moment(snapshot.wifiSince) }) : tr('operations.noWiFiData')}</span>{/if}
  </div>
  {#if inc.data?.length}<div class="row hops" role="group" aria-label={tr('operations.incidents')}>{#each inc.data as i (i.id)}<button class="button small floorPlan" onclick={() => (t = new Date(i.start).getTime() + 6e4)}><Icon n="warning" t={14} /> {i.title}, {moment(i.start)}</button>{/each}</div>{/if}<!-- the rail is a drawing: here each incident is reachable by keyboard and screen reader -->
</div>

{#if snapshot}
  <Front {ports} bind:chosen />
  {#if chosen}{@const p = ports.find((y) => y.port === chosen)}{#if p}<p class="row pt"><b>{p.port}</b><span>{p.description}</span><span class="dim">{tr('operations.exitsEnters', { state: value(p.state), inBps: bps(p.inBps), outBps: bps(p.outBps) })}</span></p>{/if}{/if}
  <div class="two">
    <section>
      <div class="row floors" role="group" aria-label={tr('operations.floor')}>{#each FLOORS as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => (floor = p.id)}>{p.title}</button>{/each}</div>
      <Rings {floor} aps={map.data?.aps ?? []} rings={snapshot.rings} devices={eq.data ?? []} />
    </section>
    <section>
      {#if snapshot.wifiSince}<h2>{tr('operations.clients3', { n: snapshot.clients.length })}</h2>
      <ul>{#each snapshot.clients as c (c.mac)}<li><span class="grows">{c.name ?? c.mac}</span><span class="dim">{c.ap}</span><Signal rssi={c.rssi} quality={c.quality} /></li>{:else}<li class="dim">{tr('operations.nobody')}</li>{/each}</ul>
      {:else}<h2>{tr('operations.clients')}</h2><p class="dim">{tr('operations.noWiFiData')}</p>{/if}
    </section>
  </div>
{:else if !error}<p class="empty">{tr('operations.readingMoment')}</p>{/if}

<style>
  .clock { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end; gap: 1rem 3rem; margin-bottom: 1.6rem; } .when { display: flex; align-items: center; gap: 1rem; margin: 0; font: 300 clamp(1.6rem, 2.6vw, 2.6rem) var(--headings); }
  dl { display: flex; gap: 2.4rem; margin: 0; } dt { font-size: 0.83rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 2.1rem; line-height: 1.15; font-weight: 300; }
  .bar { margin-bottom: 2.4rem; } .rail { position: relative; height: 2.4rem; border-bottom: 1px solid var(--edge-strong); } .inc { position: absolute; bottom: 0; height: 1rem; padding: 0; border: 0; background: var(--down); cursor: pointer; } .day { position: absolute; top: 0; padding-left: 0.4rem; border-left: 1px solid var(--edge-strong); font-size: 0.75rem; color: var(--t3); white-space: nowrap; height: 100%; }
  input { display: block; width: 100%; height: 2.75rem; margin: -0.6rem 0 0.6rem; appearance: none; background: none; cursor: grab; }
  input::-webkit-slider-runnable-track { height: 1px; background: var(--metal-edge); } input::-moz-range-track { height: 1px; background: var(--metal-edge); }
  input::-webkit-slider-thumb { appearance: none; width: 1.3rem; height: 1.3rem; margin-top: -0.65rem; rotate: 45deg; background: linear-gradient(135deg, var(--light), var(--metal) 45%, var(--deep)); border: 0; box-shadow: 0 0 0 4px var(--bg), 0 0 0 5px var(--deep); }
  input::-moz-range-thumb { width: 1.3rem; height: 1.3rem; border: 0; border-radius: 0; rotate: 45deg; background: linear-gradient(135deg, var(--light), var(--metal) 45%, var(--deep)); }
  .hops { gap: 0.45rem; } .hops .dim { font-size: 0.85rem; margin-left: 0.6rem; }
  .two { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: 2rem clamp(2rem, 4vw, 4.5rem); margin-top: 2.4rem; } .floors { margin-bottom: 1rem; } li { display: flex; align-items: center; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--edge); font-size: 0.9rem; } h2 { margin-bottom: 0.5rem; } .pt { margin: 1.2rem 0 0; }
  @media (max-width: 980px) { .two { grid-template-columns: minmax(0, 1fr); } .day:nth-of-type(odd) { font-size: 0; } }
</style>
