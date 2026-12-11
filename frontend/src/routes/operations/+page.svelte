<script lang="ts">
  import { CONNECTOR } from '#lib/network/controllers';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { duration, ago, num } from '#lib/format';
  import { useDevices } from '#lib/state/readings';
  import { expires } from '#lib/devices/detail';
  import Load from '#lib/components/Load.svelte';
  import { SOURCE } from '#lib/operations/names';
  import { isMac } from '#lib/network/events';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('health', () => request(api.GET('/operations/health')), 'health');
  const rHost = use('host', () => request(api.GET('/operations/host')), 'sources');
  const rF = use('sources', () => request(api.GET('/settings/sources')), 'sources');
  const rI = use('internet', () => request(api.GET('/operations/internet')), 'health');
  const eq = useDevices(), expire = $derived((eq.data ?? []).filter((e) => e.stage === 'in_use' && expires(e) === 'soon').length);
  const LEVEL = { problem: ['down', tr('operations.problem')], review: ['warning', tr('operations.check')], info: ['info', tr('operations.goodKnow')] } as const;
  const ORDER = { problem: 0, review: 1, info: 2 };
  const count = (l: E['Finding'][], n: E['Finding']['level']) => l.filter((h) => h.level === n).length;
  // Only a Raspberry Pi knows voltage and throttling (contract 0.1).
  const notices = (p: E['HostHealth']) => (p.isRaspberryPi ? [p.undervoltageNow && tr('operations.undervoltageNow'), p.throttledNow && tr('operations.throttledNow'), !p.undervoltageNow && p.undervoltageSinceBoot && tr('operations.undervoltageSinceBoot'), !p.throttledNow && p.throttledSinceBoot && tr('operations.throttledSinceBoot')].filter(Boolean) : []);
  const footer = (p: E['HostHealth']) => tr('operations.onAgo', { diskFreeGb: p.diskFreeGb == null ? '' : tr('operations.gbFree', { diskFreeGb: num(p.diskFreeGb, 1) }), uptimeH: duration(p.uptimeH * 60) });
</script>

<Title title={tr('operations.health')} />
<div class="two">
  <div>
    <Load {r} empty={tr('operations.nothingReportNetworkGood')}>
      {#snippet children(l)}
        <p class="large">{count(l, 'problem') ? tr('operations.problems', { n: count(l, 'problem') }) : tr('operations.noProblems')}<span class="dim">, {tr('operations.thingsCheck', { n: count(l, 'review') })}</span></p>
        <ul class="hall">
          {#each [...l].sort((a, b) => ORDER[a.level] - ORDER[b.level]) as h (h.rule + h.object)}
            <li class={h.level}><span class="ic"><Icon n={LEVEL[h.level][0]} t={22} title={LEVEL[h.level][1]} /></span><div><h3>{#if h.device}<a href="/devices/{h.device}">{h.name ?? h.object}</a>{:else if isMac(h.object)}<a href="/network/record/{h.object}">{h.name ?? h.object}</a>{:else}{h.name ?? h.object}{/if}{#if h.name && h.object === h.port}<span class="dim">, {h.object}</span>{/if}</h3><p>{h.what}</p><p class="dim">{tr('operations.checks', { review: h.review.charAt(0).toLowerCase() + h.review.slice(1) })}</p>{#if h.port}<a href="/network/switch?port={encodeURIComponent(h.port)}">{tr('operations.view', { port: h.port })}</a>{/if}</div></li>
          {/each}
        </ul>
      {/snippet}
    </Load>
    {#if expire}<p class="dim expire"><Icon n="clock" t={16} /> <a href="/devices?warranty=soon">{tr('operations.warrantiesAboutExpire', { n: expire })}</a></p>{/if}
  </div>
  <div class="col">
    <section><h2>{tr('operations.internet')}</h2><Load r={rI} shape="figures">{#snippet children(n)}
      <dl class="figures"><div><dt>{tr('operations.latency')}</dt><dd><NumberText v={n.latencyMs} u="ms" /></dd></div><div><dt>{tr('operations.packetLoss')}</dt><dd><NumberText v={n.lossPct} d={1} u="%" /></dd></div><div><dt>{tr('operations.measuredDownload')}</dt><dd><NumberText v={n.downloadMbps} u="Mb/s" /></dd></div><div><dt>{tr('operations.measuredUpload')}</dt><dd><NumberText v={n.uploadMbps} u="Mb/s" /></dd></div></dl>
      {#if n.downMinutes7d != null}<p>{tr('operations.timeWithoutInternet7', { downMinutes7d: n.downMinutes7d ? `${num(n.downMinutes7d)} min` : tr('operations.nothing') })}</p>{/if}<p class="dim">{tr('operations.n7Days30Speed', { outages7d: tr('operations.outages2', { n: n.outages7d }), outages30d: num(n.outages30d), measuredSpeed: ago(n.measuredSpeed), lastOutage: n.lastOutage ? tr('operations.lastOneLasted', { minutes: duration(n.lastOutage.minutes) }) : '' })}</p>
    {/snippet}</Load></section>
    <section class="host"><h2>{tr('operations.server2')}</h2><Load r={rHost} shape="figures">{#snippet children(p)}
      <dl class="figures"><div><dt>{tr('operations.temperature')}</dt><dd><NumberText v={p.temperature} d={1} u="°C" /></dd></div><div><dt>{tr('operations.memory')}</dt><dd><NumberText v={p.ramPct} u="%" /></dd></div><div><dt>{tr('operations.disk')}</dt><dd><NumberText v={p.diskPct} u="%" /></dd></div><div><dt>{tr('operations.load')}</dt><dd><NumberText v={p.load} d={2} /></dd></div></dl>
      {#each notices(p) as a (a)}<p class="warning-t row"><Icon n="warning" t={16} /> {a}</p>{/each}
      <p class="dim">{#if p.isRaspberryPi && !p.undervoltageNow && !p.undervoltageSinceBoot}{tr('operations.goodVoltage', { p: !p.throttledNow && !p.throttledSinceBoot ? tr('operations.noThrottling') : '' })}{/if}{footer(p)}</p>
    {/snippet}</Load></section>
    <section><h2>{tr('operations.sources')}</h2><Load r={rF}>{#snippet children(l)}{@const badStreams = l.filter((f) => f.state !== 'ok')}
      <ul>{#each badStreams as f (f.id)}<li class="source"><Icon n={f.state === 'down' ? 'down' : 'warning'} t={16} />{#if f.id in CONNECTOR}<a href="/network/controllers#c-{f.id}"><b>{SOURCE[f.id] ?? f.id}</b></a>{:else}<b>{SOURCE[f.id] ?? f.id}</b>{/if}<span class="dim">{f.error ?? tr('operations.noDetail')}, {ago(f.lastGood)}</span></li>{/each}</ul>
      <p class="dim">{tr('operations.readingFine', { count: l.length - badStreams.length, count2: l.length })} <a href="/settings/sources">{tr('operations.seeThemAll')}</a></p>{/snippet}</Load></section>
  </div>
</div>

<style>
  .two { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 3rem clamp(2rem, 6vw, 7rem); } .col { display: grid; gap: 2.8rem; align-content: start; }
  .large { font: 300 1.9rem var(--headings); margin-bottom: 1.6rem; }
  .hall li { display: grid; grid-template-columns: 3rem 1fr; padding: 1.2rem 0; border-top: 1px solid var(--edge); } .hall p { margin: 0.2rem 0 0; } .problem .ic { color: var(--down); } .review .ic { color: var(--warning); } .info .ic { color: var(--t3); } .hall h3 { font-size: 1.12rem; } .hall a { text-decoration-color: var(--edge-strong); text-underline-offset: 0.25em; }
  .expire { display: flex; align-items: center; gap: 0.6rem; margin-top: 1.4rem; } h2 { margin-bottom: 0.9rem; } .figures { display: flex; flex-wrap: wrap; gap: 1rem 2.2rem; margin: 0 0 1rem; } dt { font-size: 0.83rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.6rem; line-height: 1.2; }
  .source { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.8rem; padding: 0.5rem 0; color: var(--warning); } .source b { color: var(--t1); font-weight: 500; }
  @media (max-width: 980px) { .two { grid-template-columns: minmax(0, 1fr); } }
</style>
