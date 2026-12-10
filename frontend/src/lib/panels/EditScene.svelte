<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { SCENE_ICON } from './types';
  let { scene, onSave, onClose }: { scene: E['Scene'] | null; onSave: (e: E['Scene'] | null) => void; onClose: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta al abrir)
  let yes = $state(!!scene), theme = $state<string>(scene?.theme ?? ''), icon = $state<E['Scene']['icon']>(scene?.icon ?? 'moon'), cams = $state<string[]>([...(scene?.cameras ?? [])]);
  const r = use('cameras', () => request(api.GET('/cameras')), 'inventory');
</script>

<form onsubmit={(e) => { e.preventDefault(); onSave(yes ? { theme: (theme || null) as E['Scene']['theme'], cameras: $state.snapshot(cams), icon } : null); }}>
  <p class="dim">{tr('panels.sceneChangesThemeTurns')}</p>
  <label class="checkbox"><input type="checkbox" bind:checked={yes} /> {tr('panels.panelScene')}</label>
  {#if yes}
    <label class="label">{tr('panels.theme')}<select class="field" bind:value={theme}><option value="">{tr('panels.usualOne')}</option><option value="gold">{tr('common.gold')}</option><option value="ivory">{tr('common.ivory')}</option></select></label>
    <label class="label">{tr('panels.icon')}<select class="field" bind:value={icon}>{#each Object.entries(SCENE_ICON) as [k, n] (k)}<option value={k}>{n()}</option>{/each}</select></label>
    <fieldset><legend>{tr('panels.camerasTurns')}</legend>{#each r.data ?? [] as c (c.id)}<label class="checkbox"><input type="checkbox" bind:group={cams} value={c.id} disabled={!cams.includes(c.id) && cams.length >= 16} /> {c.name}</label>{/each}</fieldset>
  {/if}
  <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('common.cancel')}</button><button class="button main">{tr('panels.done')}</button></div>
</form>

<style>form { display: grid; gap: 1rem; } fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; }</style>
