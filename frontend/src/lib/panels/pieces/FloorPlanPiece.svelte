<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { useDiagram, useDevices, useSummary } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { FLOORS } from '#lib/home/iso';
  import IsoHome from '#lib/home/IsoHome.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { floor }: { floor: string | null } = $props();
  const eq = useDevices(), d = useDiagram(), r = useSummary();
  const stateOf = (e: E['Device']) => live.states.get(e.id) ?? e.state;
  const there = $derived(floor === null || FLOORS.some((p) => p.id === floor));
</script>

{#if there}<div class="m"><IsoHome devices={eq.data ?? []} links={d.data?.links} traffic={(live.summary ?? r.data)?.traffic} {stateOf} {floor} noControls /></div>{:else}<p class="note"><Icon n="unknown" t={16} /> {tr('panels.floorNoLongerExists')}</p>{/if}

<style>.m { height: 100%; min-height: 0; }</style>
