<script lang="ts">
  // The wall screen: its panel if one was set; otherwise the usual one. No handles or buttons.
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { Turns } from '#lib/cameras/turns.svelte';
  import { scene } from '#lib/state/scene.svelte';
  import { use } from '#lib/state/resource.svelte';
  import Wall from '#lib/home/Wall.svelte';
  import PiecePanel from './PiecePanel.svelte';
  import Grid from './Grid.svelte';
  import { pieceName } from './types';
  const r = use('wall-panel', () => request(api.GET('/wall/panel')), 'panel'), turns = new Turns(2);
  const p = $derived(r.data?.panel ?? null);
  $effect(() => { const e = p?.scene ?? null; untrack(() => { if (e) scene.set(e); else scene.remove(); }); return () => scene.remove(); });
</script>

{#if p}<main class="panel-wall"><Grid pieces={p.pieces} name={pieceName}>{#snippet piece(x)}<PiecePanel p={x} {turns} wall />{/snippet}</Grid></main>{:else if r.data || r.error}<Wall />{/if}

<style>.panel-wall { min-height: 100dvh; padding: 1.2rem; } .panel-wall :global(.touches) { display: none; }</style>
