<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { value } from '#lib/language/values';
  import { ago } from '#lib/format';
  import { metric } from '#lib/operations/names';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  import NumberText from '#lib/components/Number.svelte';
  let { key, hours, chart, height }: { key: string; hours: number; chart: boolean; height: number } = $props();
  const eq = useDevices();
  const r = untrack(() => { const c = key, h = hours; return use(`metric:${c}:${h}`, () => request(api.GET('/operations/metrics/{key}', { params: { path: { key: c }, query: { hours: h } } })), 'metricas'); });
  const name = $derived(metric(key, (id) => eq.data?.find((e) => e.id === id)?.name));
  // Measured data has no event of its own: it is requested again with the readings, at most once a minute (traffic arrives every 10 s); the same data is not repainted.
  let last = Date.now();
  $effect(() => live.al('traffic', () => { if (Date.now() - last < 60_000) return; last = Date.now(); void r.load(); }));
</script>

<Load {r} shape={chart ? 'chart' : 'figures'} rows={1}>
  {#snippet children(s)}{@const u = s.points.filter((p) => p.v !== null).at(-1)}
    {#if chart}<Chart series={[{ name, series: s }]} height={Math.max(5, height * 9 - 8)} />
    {:else}<p class="n">{#if u}<NumberText v={u.v} d={1} u={value(s.unit)} metal />{:else}{tr('panels.noData')}{/if}</p><p class="dim">{name}{u ? `, ${ago(u.t)}` : ''}</p>{/if}
  {/snippet}
</Load>

<style>p { margin: 0; } .n { display: flex; font-size: 2.3rem; line-height: 1.1; } .dim { font-size: 0.8rem; }</style>
