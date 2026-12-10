<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { useDiagram, useDevices, usePending } from '#lib/state/readings';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  const d = useDiagram(), eq = useDevices(), pa = usePending();
</script>

<Title title={tr('network.network')} />
<Load r={d} shape="map">
  {#snippet children(diagram)}
    {#await import('#lib/network/Editor.svelte')}<p class="empty">{tr('network.openingDiagram')}</p>{:then m}
      <m.default {diagram} devices={eq.data ?? []} listPending={pa.data ?? []} reload={d.load} />
    {:catch}<p class="empty">{tr('network.couldntOpenDiagramReload')}</p>{/await}
  {/snippet}
</Load>
