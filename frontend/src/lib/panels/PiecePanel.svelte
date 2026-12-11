<script lang="ts">
  // A tile: requests only its own data. What it names may no longer exist, and it says so.
  import { tr } from '#lib/language/language.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Cameras from './pieces/Cameras.svelte';
  import Figure from './pieces/Number.svelte';
  import States from './pieces/States.svelte';
  import Print from './pieces/Print.svelte';
  import Internet from './pieces/Internet.svelte';
  import Presence from './pieces/Presence.svelte';
  import FloorPlanPiece from './pieces/FloorPlanPiece.svelte';
  import Port from './pieces/Port.svelte';
  import { incomplete, pieceName, type Piece } from './types';
  let { p, turns, wall = false }: { p: Piece; turns: import('#lib/cameras/turns.svelte').Turns; wall?: boolean } = $props();
  const key = $derived(JSON.stringify([p.cameras, p.devices, p.metric, p.hours, p.port, p.floor, p.people]));
</script>

<section class="p {p.type}" aria-label={pieceName(p)}>
  <h2>{pieceName(p)}</h2>
  <div class="body">
    {#if incomplete(p)}<p class="note"><Icon n="info" t={16} /> {tr('panels.chooseWhatShows')}</p>
    {:else}{#key key}
      {#if p.type === 'cameras'}<Cameras ids={p.cameras ?? []} {turns} />
      {:else if p.type === 'floorPlan'}<FloorPlanPiece floor={p.floor ?? null} />
      {:else if p.type === 'presence'}<Presence people={p.people} />
      {:else if p.type === 'internet'}<Internet />
      {:else if p.type === 'states'}<States devices={p.devices} links={!wall} />
      {:else if p.type === 'serve'}<States serve links={!wall} />
      {:else if p.type === 'number' || p.type === 'chart'}<Figure key={p.metric!} hours={p.hours ?? 24} chart={p.type === 'chart'} height={p.height} />
      {:else if p.type === 'port'}<Port port={p.port!} />
      {:else if p.type === 'print'}<Print />
      {:else}<p class="note"><Icon n="unknown" t={16} /> {tr('panels.pieceIsntKnown')}</p>{/if}
    {/key}{/if}
  </div>
</section>

<style>
  .p { display: flex; flex-direction: column; height: 100%; padding: 0.8rem 1rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); background: #0b0b0e; overflow: hidden; } h2 { flex: none; margin: 0 0 0.4rem; font: 400 0.85rem var(--text-font); color: var(--t2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .body { flex: 1; min-height: 0; overflow: auto; } .cameras .body, .floorPlan .body { overflow: hidden; }
</style>
