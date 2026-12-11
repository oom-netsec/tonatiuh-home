<script lang="ts">
  // Several series in one chart. If one couldn't be read, the rest show and it says which is missing.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Load from '#lib/components/Load.svelte';
  import Chart from '#lib/components/Chart.svelte';
  let { l, hours = 24, range, height }: { l: { key: string; name: string; unit?: string }[]; hours?: number; range?: [number, number]; height: number } = $props();
  const r = untrack(() => { const x = l, h = hours; return use(`series:${h}:${x.map((y) => y.key).join()}`, async () => {
    const all = await Promise.allSettled(x.map((y) => request(api.GET('/operations/metrics/{key}', { params: { path: { key: y.key }, query: { hours: h } } }))));
    const bad = all.find((t) => t.status === 'rejected');
    if (bad && all.every((t) => t.status === 'rejected')) throw bad.reason;
    return all.map((t) => (t.status === 'fulfilled' ? t.value : null));
  }); });
</script>

<Load {r} shape="chart">{#snippet children(s)}
  <Chart series={s.map((series, i) => ({ series: series ?? { key: l[i]!.key, unit: l[i]!.unit ?? '', perHour: false, points: [] }, name: l[i]!.name, unit: l[i]!.unit }))} {range} decimals={0} {height} />
  {#each l.filter((_, i) => !s[i]) as x (x.key)}<p class="dim">{tr('operations.couldntRead', { name: x.name })}</p>{/each}
{/snippet}</Load>
