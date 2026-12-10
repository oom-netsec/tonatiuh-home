<script lang="ts">
  // En Base, cada cámara espera a que la toquen, o a una escena que la encienda. En los demás niveles, las que están a la vista, hasta el tope.
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import type { Turns } from '#lib/cameras/turns.svelte';
  import { scene } from '#lib/state/scene.svelte';
  import { level } from '#lib/state/level.svelte';
  import { use } from '#lib/state/resource.svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import Camera from '#lib/cameras/Camera.svelte';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { ids, turns }: { ids: string[]; turns: Turns } = $props();
  const r = use('cameras', () => request(api.GET('/cameras')), 'inventory');
  const unique = $derived([...new Set(ids)]); // repetidas tronarían la vista
  const touched = new SvelteMap<string, boolean>();
  const live = (id: string) => touched.get(id) ?? (scene.cameras.has(id) || level.current !== 'base');
</script>

<Load {r} shape="cards" rows={1}>
  {#snippet children(l)}
    <div class="cams" class:alone={unique.length === 1}>
      {#each unique as id (id)}{@const c = l.find((x) => x.id === id)}
        {#if c}<Camera {c} live={live(id)} {turns} fills onTouch={() => touched.set(id, !live(id))} says={live(id) ? tr('panels.turnOff', { name: c.name }) : tr('panels.turnOnCamera', { name: c.name })} />
        {:else}<p class="note"><Icon n="unknown" t={16} /> {tr('panels.cameraNoLongerExists')}</p>{/if}
      {/each}
    </div>
  {/snippet}
</Load>

<style>.cams { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr)); grid-auto-rows: 1fr; gap: 0.6rem; height: 100%; } .alone { grid-template-columns: 1fr; }</style>
