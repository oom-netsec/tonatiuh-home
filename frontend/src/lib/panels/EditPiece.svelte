<script lang="ts">
  // Los datos de una pieza, según su tipo.
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices, useSummary, useSwitch } from '#lib/state/readings';
  import { FLOORS } from '#lib/home/iso';
  import { metric } from '#lib/operations/names';
  import { searchable } from '#lib/format';
  import { WIDTH, HEIGHT } from './grid';
  import { incomplete, pieceName, type Piece } from './types';
  let { p, onSave, onClose }: { p: Piece; onSave: (p: Piece) => void; onClose: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta uno por pieza)
  let b = $state<Piece>(structuredClone($state.snapshot(p))), q = $state('');
  const cams = use('cameras', () => request(api.GET('/cameras')), 'inventory'), eq = useDevices(), sw = useSwitch(), result = useSummary(), keys = use('keys', () => request(api.GET('/operations/metrics')));
  const name = (k: string) => metric(k, (id) => eq.data?.find((e) => e.id === id)?.name);
  const devices = $derived((eq.data ?? []).filter((e) => e.stage === 'in_use' && (!q || searchable(e.name).includes(searchable(q)))));
  const changes = (l: string[] | undefined, id: string, yes: boolean) => (yes ? [...(l ?? []), id] : (l ?? []).filter((x) => x !== id));
  function saves(ev: SubmitEvent) {
    ev.preventDefault();
    const x: Piece = $state.snapshot(b);
    x.title = x.title?.trim() || null;
    for (const k of ['devices', 'people'] as const) if (!x[k]?.length) delete x[k]; // sin él, todos
    if (!x.floor) delete x.floor;
    onSave(x);
  }
</script>

<form onsubmit={saves}>
  <label class="label">{tr('panels.title')}<input class="field" value={b.title ?? ''} oninput={(e) => (b.title = e.currentTarget.value)} maxlength="40" placeholder={pieceName({ ...b, title: null })} autocomplete="off" /></label>
  {#if b.type === 'cameras'}<fieldset><legend>{tr('panels.whichOnes')}</legend>{#each cams.data ?? [] as c (c.id)}<label class="checkbox"><input type="checkbox" checked={b.cameras?.includes(c.id)} disabled={!b.cameras?.includes(c.id) && (b.cameras?.length ?? 0) >= 16} onchange={(e) => (b.cameras = changes(b.cameras, c.id, e.currentTarget.checked))} /> {c.name}</label>{/each}</fieldset>
  {:else if b.type === 'states'}<fieldset><legend>{tr('panels.whichOnesNoneAll')}</legend><label class="label">{tr('panels.search')}<input class="field" bind:value={q} autocomplete="off" /></label><div class="roll">{#each devices as e (e.id)}<label class="checkbox"><input type="checkbox" checked={b.devices?.includes(e.id)} disabled={!b.devices?.includes(e.id) && (b.devices?.length ?? 0) >= 40} onchange={(ev) => (b.devices = changes(b.devices, e.id, ev.currentTarget.checked))} /> {e.name}</label>{/each}</div></fieldset>
  {:else if b.type === 'presence'}<fieldset><legend>{tr('panels.whichOnesNoneAll')}</legend>{#each result.data?.presence ?? [] as x (x.device)}<label class="checkbox"><input type="checkbox" checked={b.people?.includes(x.device)} onchange={(ev) => (b.people = changes(b.people, x.device, ev.currentTarget.checked))} /> {x.name}</label>{/each}</fieldset>
  {:else if b.type === 'number' || b.type === 'chart'}<label class="label">{tr('panels.measurement')}<select class="field" bind:value={b.metric} required><option value={undefined}>—</option>{#each [...new Set([...(b.metric ? [b.metric] : []), ...(keys.data ?? [])])] as k (k)}<option value={k}>{name(k)}</option>{/each}</select></label>
    {#if b.type === 'chart'}<label class="label">{tr('panels.howLong')}<select class="field" bind:value={b.hours}>{#each [6, 24, 72, 168] as h (h)}<option value={h}>{tr('panels.hours', { n: h })}</option>{/each}</select></label>{/if}
  {:else if b.type === 'port'}<label class="label">{tr('panels.port')}<select class="field" bind:value={b.port} required><option value={undefined}>—</option>{#each [...new Set([...(b.port ? [b.port] : []), ...(sw.data?.ports.map((x) => x.port) ?? [])])] as x (x)}<option value={x}>{x} {sw.data?.ports.find((y) => y.port === x)?.description ?? ''}</option>{/each}</select></label>
  {:else if b.type === 'floorPlan'}<label class="label">{tr('panels.floor')}<select class="field" value={b.floor ?? ''} onchange={(e) => (b.floor = e.currentTarget.value || undefined)}><option value="">{tr('panels.wholeHouse')}</option>{#each FLOORS as x (x.id)}<option value={x.id}>{x.title}</option>{/each}</select></label>{/if}
  <div class="row"><label class="label">{tr('panels.width14')}<input class="field" type="number" min="1" max={WIDTH} bind:value={b.width} /></label><label class="label">{tr('panels.height13')}<input class="field" type="number" min="1" max={HEIGHT} bind:value={b.height} /></label></div>
  <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('common.cancel')}</button><button class="button main" disabled={incomplete(b) || !(b.width >= 1 && b.width <= WIDTH && b.height >= 1 && b.height <= HEIGHT)}>{tr('panels.done')}</button></div>
</form>

<style>form { display: grid; gap: 1.1rem; } fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } .roll { max-height: 16rem; overflow: auto; } .row .field { width: 6rem; }</style>
