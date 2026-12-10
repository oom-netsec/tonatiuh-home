<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  let { port, name }: { port: string; name: string } = $props();
  const r = untrack(() => { const key = `sw.${port}.discards`; return use(`metrica:${key}:24`, () => request(api.GET('/operations/metrics/{key}', { params: { path: { key }, query: { hours: 24 } } }))); });
</script>

<p class="dim">{tr('network.hourlyDropsPacketsSwitch', { name, port })}</p>
<Load {r} shape="chart">{#snippet children(s)}<Chart series={[{ name: tr('network.drops'), series: s }]} unit={tr('network.perHour')} decimals={0} height={8} />{/snippet}</Load>
