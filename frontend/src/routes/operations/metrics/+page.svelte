<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { replaceState } from '$app/navigation';
  import { page } from '$app/state';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { bytes, duration, shortDate, num } from '#lib/format';
  import { useDevices } from '#lib/state/readings';
  import { metric } from '#lib/operations/names';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  import Grouped from '#lib/operations/Grouped.svelte';
  import Metric from '#lib/operations/Metric.svelte';
  const rK = use('keys', () => request(api.GET('/operations/metrics')));
  const rE = use('estadisticas:14', () => request(api.GET('/operations/statistics', { params: { query: { days: 14 } } })));
  let key = $state(untrack(() => page.url.searchParams.get('key') ?? '')), hours = $state(24);
  const current = $derived(key || (rK.data?.[0] ?? ''));
  const eq = useDevices();
  const name = (k: string) => metric(k, (id) => eq.data?.find((e) => e.id === id)?.name, (mac) => eq.data?.find((e) => e.interfaces.some((i) => i.mac === mac))?.name);
  const RANGE = [[6, tr('operations.n6Hours')], [24, tr('operations.oneDay')], [168, tr('operations.oneWeek')], [720, tr('operations.oneMonth')]] as const;
  const order = new Order<E['DailyStatistic']>('metrics', { day: (d) => d.date, max: (d) => d.maxClients, new: (d) => d.new, hops: (d) => d.hops, outages: (d) => d.portOutages }); // 1.20
</script>

<Title title={tr('operations.metrics')} />
<Load r={rK} empty={tr('operations.noMeasurementsStoredYet')}>
  {#snippet children(ks)}
    <div class="row chooses">
      <label class="grows"><span class="viewer-only">{tr('operations.measurement')}</span><select class="field" value={current} onchange={(e) => { key = e.currentTarget.value; replaceState(`?key=${encodeURIComponent(key)}`, {}); }}>{#each ks as k (k)}<option value={k}>{name(k)}</option>{/each}</select></label>
      <div class="row" role="group" aria-label={tr('operations.range')}>{#each RANGE as [h, t] (h)}<button class="button small" aria-pressed={hours === h} onclick={() => (hours = h)}>{t}</button>{/each}</div>
    </div>
    {#key `${current}:${hours}`}<Metric key={current} {hours} name={name(current)} />{/key}
  {/snippet}
</Load>
{#if rK.data}<Grouped keys={rK.data} {hours} />{/if}
<section>
  <h2>{tr('operations.dayDay')}</h2>
  <Load r={rE} empty={tr('operations.noCompletedDaysYet')}>
    {#snippet children(l)}
      <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="day">{tr('operations.day')}</SortHeader><SortHeader or={order} k="max" class="right">{tr('operations.peakClients')}</SortHeader><SortHeader or={order} k="new" class="right">{tr('operations.new')}</SortHeader><SortHeader or={order} k="hops" class="right">{tr('operations.roams')}</SortHeader><SortHeader or={order} k="outages" class="right">{tr('operations.portDrops')}</SortHeader><th>{tr('operations.busiestPort')}</th><th>{tr('operations.home')}</th></tr></thead>
        <tbody>{#each order.sort(l) as d (d.date)}<tr><td class="main">{shortDate(`${d.date}T12:00:00`)}</td><td data-e={tr('operations.peakClients')} class="right nums">{num(d.maxClients)}{d.peakHour ? tr('operations.a', { peakHour: d.peakHour }) : ''}</td><td data-e={tr('operations.new')} class="right nums">{num(d.new)}</td><td data-e={tr('operations.roams')} class="right nums">{num(d.hops)}</td><td data-e={tr('operations.drops')} class="right nums" class:warning-t={d.portOutages > 0}>{num(d.portOutages)}</td><td data-e={tr('operations.busiest')}>{d.topPorts[0] ? `${d.topPorts[0].port}, ${bytes(d.topPorts[0].bytes)}` : '—'}</td><td data-e={tr('operations.home')} class="dim">{Object.entries(d.presenceMinutes).map(([k, v]) => `${k} ${duration(v)}`).join(', ') || '—'}</td></tr>{/each}</tbody></table></div>
    {/snippet}
  </Load>
</section>

<style>.chooses { margin-bottom: 1.6rem; } .chooses .grows { max-width: 26rem; } section { margin-top: 3.4rem; } h2 { margin-bottom: 1rem; }</style>
