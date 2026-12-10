<script lang="ts">
  import { value } from '#lib/language/values';
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  import NumberText from '#lib/components/Number.svelte';
  let { key, hours, name }: { key: string; hours: number; name: string } = $props();
  const r = untrack(() => { const c = key, h = hours; return use(`metrica:${c}:${h}`, () => request(api.GET('/operations/metrics/{key}', { params: { path: { key: c }, query: { hours: h } } }))); });
  const vs = $derived(r.data?.points.flatMap((p) => (p.v === null ? [] : [p.v])) ?? []);
</script>

<Load {r} shape="chart">
  {#snippet children(s)}
    <dl><div><dt>{tr('operations.latest')}</dt><dd><NumberText v={vs.at(-1)} d={1} u={value(s.unit)} metal /></dd></div><div><dt>{tr('operations.minimum')}</dt><dd><NumberText v={vs.length ? Math.min(...vs) : null} d={1} u={value(s.unit)} /></dd></div><div><dt>{tr('operations.maximum')}</dt><dd><NumberText v={vs.length ? Math.max(...vs) : null} d={1} u={value(s.unit)} /></dd></div></dl>
    <Chart series={[{ name, series: s }]} height={17} />
    {#if s.perHour}<p class="dim">{tr('operations.hourlyAverageBandSpans')}</p>{/if}
  {/snippet}
</Load>

<style>dl { display: flex; align-items: flex-end; flex-wrap: wrap; gap: 1rem 3rem; margin: 0 0 1rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.6rem; line-height: 1.2; } div:first-child dd { font-size: 3rem; font-weight: 300; line-height: 1.1; }</style>
