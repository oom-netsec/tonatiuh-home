<script lang="ts">
  // The history of something on the network: a device's, or an unregistered MAC's.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { duration, shortDate, num } from '#lib/format';
  import NumberText from '#lib/components/Number.svelte';
  let { x }: { x: E['Record'] | E['MacRecord'] } = $props();
  const parts = (m: Record<string, number>) => { const t = Object.values(m).reduce((a, b) => a + b, 0) || 1; return Object.entries(m).sort((a, b) => b[1] - a[1]).map(([k, v]) => ({ k, v, f: v / t })); };
  const mx = $derived(Math.max(1, ...x.perHour));
</script>

<dl class="figures">
  <div><dt>{tr('devices.connected2')}</dt><dd><NumberText v={x.minutes / 60} u="h" metal /></dd></div>
  <div><dt>{tr('devices.roams')}</dt><dd><NumberText v={x.hops} /></dd></div>
  <div><dt>{tr('devices.disconnects')}</dt><dd><NumberText v={x.exits} /></dd></div>
  {#if x.signal}<div><dt>{tr('devices.signal')}</dt><dd><NumberText v={x.signal.avg} u="dBm" /></dd></div>{/if}
</dl>
<h3>{tr('devices.when')}</h3>
<div class="hours" role="img" aria-label={tr('devices.minutesConnectedHourDay')}>{#each x.perHour as v, h (h)}<span title="{h}:00, {num(v)}"><i data-grows="y" style:transform="scaleY({Math.max(0.01, v / mx)})"></i>{#if h % 6 === 0}<small>{h}</small>{/if}</span>{/each}</div>
<div class="twocol">
  {#each [[tr('devices.accessPoint2'), x.byAp], [tr('devices.band'), x.byBand]] as [t, m] (t)}
    <div><h3>{t}</h3>{#each parts(m as Record<string, number>) as p (p.k)}<div class="part"><span>{p.k}</span><span class="nums dim">{duration(p.v)}</span><i class="line"><b data-grows="x" style:transform="scaleX({p.f})"></b></i></div>{:else}<p class="dim">{tr('devices.noWiFi')}</p>{/each}</div>
  {/each}
</div>
<p class="dim footer">{x.first ? tr('devices.firstSeen', { first: shortDate(x.first) }) : ''}{x.ssids.length ? tr('devices.network', { v1: x.ssids.join(', ') }) : ''}{x.ips.length ? tr('devices.hasUsed', { v1: x.ips.join(', ') }) : ''}{x.ports.length ? tr('devices.ports', { v1: x.ports.join(', ') }) : ''}</p>

<style>
  h3 { margin-bottom: 0.4rem; } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; }
  .figures { display: flex; flex-wrap: wrap; gap: 1rem 2.6rem; align-items: flex-end; margin: 0 0 1.6rem; } .figures dd { display: flex; font-size: 1.7rem; line-height: 1.2; } .figures div:first-child dd { font-size: 2.9rem; font-weight: 300; line-height: 1.1; }
  .hours { display: grid; grid-template-columns: repeat(24, 1fr); gap: 3px; height: 6rem; margin: 0.8rem 0 2.4rem; } .hours span { position: relative; border-bottom: 1px solid var(--edge-strong); } .hours i { display: block; height: 100%; background: linear-gradient(180deg, var(--metal), var(--deep)); transform-origin: bottom; } .hours small { position: absolute; top: calc(100% + 0.25rem); font-size: 0.72rem; color: var(--t3); }
  .twocol { display: grid; grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr)); gap: 1.4rem 2.4rem; } h3 { margin-bottom: 0.4rem; }
  .part { display: flex; justify-content: space-between; flex-wrap: wrap; padding: 0.4rem 0; font-size: 0.9rem; } .line { width: 100%; height: 3px; margin-top: 0.3rem; background: var(--edge); overflow: hidden; } .line b { display: block; height: 100%; background: var(--metal); transform-origin: left; }
  .footer { margin-top: 1.2rem; }
</style>
