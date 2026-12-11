<script lang="ts">
  // Picks how the house looks by level. 3D is downloaded only once the device has shown it can.
  import type { E } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import IsoHome from './IsoHome.svelte';
  import { home } from './iso';
  interface Props { devices: E['Device'][]; links?: E['Link'][]; traffic?: E['Summary']['traffic']; stateOf: (e: E['Device']) => E['Device']['state']; floor?: string | null; chosen?: string | null; noControls?: boolean }
  let { floor = $bindable(null), chosen = $bindable(null), ...rest }: Props = $props();
  const threeD = $derived(level.current === '3d' && home.floors.length > 0); // without a floor plan, the isometric view says how to add one
</script>

{#if threeD}
  {#await import('./Home3D.svelte')}
    <IsoHome {...rest} bind:floor bind:chosen />
  {:then m}
    <m.default {...rest} bind:floor bind:chosen />
  {:catch}
    <IsoHome {...rest} bind:floor bind:chosen />
  {/await}
{:else}
  <IsoHome {...rest} bind:floor bind:chosen />
{/if}
