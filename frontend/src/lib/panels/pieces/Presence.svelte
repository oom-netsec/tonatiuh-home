<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { useSummary } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { FLOORS } from '#lib/home/iso';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { people }: { people?: string[] } = $props();
  const r = useSummary(), l = $derived((live.summary ?? r.data)?.presence.filter((p) => !people?.length || people.includes(p.device)) ?? []);
</script>

<Load {r} shape="lines" rows={2}>{#snippet children()}<ul>{#each l as p (p.device)}<li><Icon n={p.atHome ? 'home' : 'logout'} t={16} /><span class="grows">{p.name}</span><span class="dim">{p.atHome ? (FLOORS.find((x) => x.id === p.floor)?.title ?? p.where) : tr('panels.out')}</span></li>{:else}<li class="dim">{tr('panels.noPeopleShow')}</li>{/each}</ul>{/snippet}</Load>

<style>li { display: flex; align-items: center; gap: 0.6rem; min-height: 2rem; border-bottom: 1px solid var(--edge); font-size: 0.9rem; } .dim { font-size: 0.8rem; }</style>
