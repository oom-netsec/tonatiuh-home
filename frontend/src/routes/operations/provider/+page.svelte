<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { duration, dates, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('provider', () => request(api.GET('/operations/provider')));
  const fMonth = dates({ month: 'long', year: 'numeric', timeZone: 'UTC' }), fDay = dates({ weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' });
  const per = (p: string) => (p.length === 7 ? fMonth.format(new Date(`${p}-01T00:00:00Z`)) : fDay.format(new Date(`${p}T00:00:00Z`)).replaceAll('.', ''));
  const sum = (l: E['ProviderPeriod'][], k: 'noInternet' | 'byProvider') => l.reduce((s, x) => s + x[k], 0);
  const columns = (): Record<string, (x: E['ProviderPeriod']) => number | string | null> => ({ period: (x) => x.period, measured: (x) => x.minutes, no: (x) => x.noInternet, prov: (x) => x.byProvider, home: (x) => x.atHome, disp: (x) => x.availability, lat: (x) => x.latencyMs, low: (x) => x.downloadMbps, up: (x) => x.uploadMbps });
  const ORDER = { month: new Order<E['ProviderPeriod']>('provider-month', columns()), day: new Order<E['ProviderPeriod']>('provider-day', columns()) }; // 1.20: each table with its own
</script>

<Title title={r.data?.name ?? tr('operations.providerReport')} note={tr('operations.howLongInternetWas')}>
  {#snippet actions()}<button class="button" onclick={() => print()}><Icon n="print" t={18} /> {tr('operations.print')}</button>{/snippet}
</Title>
<Load {r} shape="figures" isEmpty={(d) => !d.days.length && !d.months.length} empty={tr('operations.firstDayAppearsOnce')}>
  {#snippet children(d)}
    {@const no = sum(d.days, 'noInternet')}
    {@const tx = sum(d.days, 'byProvider')}
    <dl class="figures"><div><dt>{tr('operations.withoutInternet30Days')}</dt><dd><NumberText v={no} u="min" metal /></dd></div><div><dt>{tr('operations.providerFault')}</dt><dd><NumberText v={tx} u="min" /></dd></div><div><dt>{tr('operations.house')}</dt><dd><NumberText v={no - tx} u="min" /></dd></div>{#if d.days[0]}<div><dt>{tr('operations.availabilityToday')}</dt><dd><NumberText v={d.days[0].availability} d={2} u="%" /></dd></div>{/if}</dl>
    {@const height = Math.max(0, ...d.days.map((x) => x.noInternet))}{@const max = height || 1 /* only for the scale: the value shown is the real one */}
    <div class="days value" role="img" aria-label={tr('operations.minutesWithoutInternetPer')}>{#each [...d.days].reverse() as x (x.period)}<span title={tr('operations.minWithoutInternetDue', { period: per(x.period), noInternet: x.noInternet, byProvider: x.byProvider })}><i class="tx" data-grows="y" style:transform="scaleY({x.byProvider / max})"></i><i class="ca" style:bottom="{(x.byProvider / max) * 100}%" style:transform="scaleY({x.atHome / max})"></i></span>{/each}</div>
    <p class="law value"><span><i class="tx"></i>{tr('operations.providerFault')}</span><span><i class="ca"></i>{tr('operations.house')}</span><span class="dim-very">{tr('operations.moreHeight', { max: height ? duration(height) : '0 min' })}</span></p>
    {#each [[tr('operations.month'), d.months, ORDER.month], [tr('operations.day2'), d.days, ORDER.day]] as [t, l, or] (t)}{@const oo = or as Order<E['ProviderPeriod']>}
      <section><h2>{t}</h2><div class="box-table"><Sort or={oo} /><table class="table tiles">
        <thead><tr><SortHeader or={oo} k="period">{tr('operations.period')}</SortHeader><SortHeader or={oo} k="measured" class="right">{tr('operations.measured')}</SortHeader><SortHeader or={oo} k="no" class="right">{tr('operations.noInternet')}</SortHeader><SortHeader or={oo} k="prov" class="right">{tr('operations.providerFault')}</SortHeader><SortHeader or={oo} k="home" class="right">{tr('operations.house2')}</SortHeader><SortHeader or={oo} k="disp" class="right">{tr('operations.availability')}</SortHeader><SortHeader or={oo} k="lat" class="right">{tr('operations.latency')}</SortHeader><SortHeader or={oo} k="low" class="right">{tr('operations.download2')}</SortHeader><SortHeader or={oo} k="up" class="right">{tr('operations.upload')}</SortHeader></tr></thead>
        <tbody>{#each oo.sort(l as E['ProviderPeriod'][]) as x (x.period)}<tr><td class="main">{per(x.period)}</td><td data-e={tr('operations.measured')} class="right nums">{duration(x.minutes)}</td><td data-e={tr('operations.noInternet')} class="right nums">{tr('operations.min', { noInternet: num(x.noInternet) })}</td><td data-e={tr('operations.providerFault')} class="right nums">{num(x.byProvider)}</td><td data-e={tr('operations.house2')} class="right nums">{num(x.atHome)}</td><td data-e={tr('operations.availability')} class="right nums">{num(x.availability, 2)} %</td><td data-e={tr('operations.latency')} class="right nums">{x.latencyMs == null ? '—' : `${num(x.latencyMs)} ms`}</td><td data-e={tr('operations.download2')} class="right nums">{x.downloadMbps == null ? '—' : `${num(x.downloadMbps)} Mb/s`}</td><td data-e={tr('operations.upload')} class="right nums">{x.uploadMbps == null ? '—' : `${num(x.uploadMbps)} Mb/s`}</td></tr>{/each}</tbody>
      </table></div></section>
    {/each}
  {/snippet}
</Load>

<style>
  .figures { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .figures div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .days { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 3px; height: 8rem; } .days span { position: relative; border-bottom: 1px solid var(--edge-strong); } .days i { position: absolute; inset: 0; transform-origin: bottom; } .days .ca { inset: auto 0; height: 100%; } .tx { background: linear-gradient(180deg, var(--metal), var(--deep)); } .ca { background: #8fa3b8; }
  .law { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin: 0.8rem 0 3rem; font-size: 0.84rem; color: var(--t2); } .law span { display: inline-flex; align-items: center; gap: 0.5rem; } .law i { width: 0.8rem; height: 0.8rem; }
  section { margin-bottom: 3rem; } h2 { margin-bottom: 1rem; }
</style>
