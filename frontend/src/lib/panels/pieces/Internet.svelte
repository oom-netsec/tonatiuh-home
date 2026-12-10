<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { useSummary } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { rate } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  const r = useSummary(), n = $derived(live.internet ?? r.data?.internet), b = $derived(rate(n?.downloadUsageBps));
</script>

<Load {r} shape="figures" rows={1}>{#snippet children()}{#if n}
  <p class:down-t={n.online === false}><Icon n={n.online ? 'ok' : n.online === false ? 'down' : 'unknown'} t={18} /> {n.online ? tr('panels.internetUp') : n.online === false ? tr('panels.noInternet') : tr('common.noData3')}</p>
  <dl><div><dt>{tr('panels.downloading')}</dt><dd><NumberText v={b.v} d={b.d} u={b.u} metal /></dd></div><div><dt>{tr('panels.latency')}</dt><dd><NumberText v={n.latencyMs} u="ms" /></dd></div></dl>
{/if}{/snippet}</Load>

<style>p { display: flex; align-items: center; gap: 0.5rem; margin: 0 0 0.5rem; } dl { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin: 0; } dt { font-size: 0.78rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.4rem; line-height: 1.15; }</style>
