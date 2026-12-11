<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  import { page } from '$app/state';
  import { fromSw, chosen, key } from './switches';
  let { port }: { port: string } = $props();
  const p = untrack(() => port); // one is mounted per port ({#key})
  const sw = chosen(page.url), r = use(key(`puerto:${p}`, sw), () => request(api.GET('/network/switch/ports/{port}', { params: { path: { port: p }, query: { hours: 24, ...fromSw(sw) } } })), 'switch');
</script>

<Load {r} shape="chart">{#snippet children(d)}<Chart series={d.series.map((series, i) => ({ name: i ? tr('network.out') : tr('network.enters'), series }))} scale={(v) => v / 1e6} unit="Mb/s" decimals={2} />{/snippet}</Load>
