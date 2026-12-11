<script lang="ts">
  // «Wall» with each home's floor plan (contract 0.2): per floor, its background (under the rooms) and its devices, which the admin places and drags. Reader and wall only view.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh } from '#lib/state/resource.svelte';
  import { useDevices, useFloors } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { homeLayout } from '#lib/home/layout.svelte';
  import { home } from '#lib/home/iso';
  import { tick } from 'svelte';
  import FloorPlan from '#lib/home/FloorPlan.svelte';
  import { fromHome, inFloorPlan } from '#lib/home/floorPlan';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Dialog from '#lib/components/Dialog.svelte';

  const LIMIT = 2 * 1024 * 1024, TYPES = ['image/png', 'image/jpeg', 'image/svg+xml'];
  const edits = session.can('moveDevice'), up = session.can('setFloorBackground'), imports = session.can('importFloors'), builds = session.can('createFloor');
  const rP = useFloors(), rE = useDevices();
  let round = $state(0), floor = $state(home.floors[0]?.id ?? ''), error = $state(''), busy = $state(false);
  const floors = $derived((void round, home.floors.map((p) => ({ id: p.id, title: p.title }))));
  const background = $derived(rP.data?.find((p) => p.id === floor)?.background ?? null);
  // A drag shows at once; it's saved on release (or after a pause with the keyboard).
  let moved = $state<Record<string, E['Location']>>({}), setting = $state<string | null>(null);
  const locationOf = (e: E['Device']) => moved[e.id] ?? e.location;
  const inFloor = $derived((rE.data ?? []).filter((e) => e.stage !== 'retired' && locationOf(e)?.floor === floor));
  const noLocation = $derived((rE.data ?? []).filter((e) => e.stage !== 'retired' && !locationOf(e)));
  const snap = (v: number, max: number) => Math.round(Math.max(0, Math.min(max, v)) / 5) * 5;

  const failure = (f: unknown) => (error = f instanceof Failure ? f.message : tr('settings.somethingWentWrong'));
  async function save(e: E['Device'], l: E['Location']) {
    try { await request(api.PUT('/devices/{device}/location', { params: { path: { device: e.id } }, body: l })); refresh('inventory'); await rE.load(); } catch (f) { failure(f); }
    // Audit: once saved (or refused), the server's place stands again, so later changes from other screens show.
    if (JSON.stringify(moved[e.id]) === JSON.stringify(l)) delete moved[e.id]; // by value: the state keeps a proxy, never the same object
  }
  const waits = new Map<string, ReturnType<typeof setTimeout>>();
  function move(e: E['Device'], x: number, y: number, wait: number) {
    const l = { angle: null, label: null, ...locationOf(e), floor, x: snap(x, home.width), y: snap(y, home.depth) };
    moved[e.id] = l;
    clearTimeout(waits.get(e.id));
    waits.set(e.id, setTimeout(() => { waits.delete(e.id); void save(e, l); }, wait));
  }
  /** From the screen point to the home, in cm. */
  function toHome(ev: PointerEvent | MouseEvent) {
    const svg = (ev.currentTarget as Element).closest('.editor')?.querySelector('svg'), m = svg?.getScreenCTM()?.inverse();
    if (!m) return null;
    const p = new DOMPoint(ev.clientX, ev.clientY).matrixTransform(m);
    return fromHome(p.x, p.y);
  }
  let drags: E['Device'] | null = null;
  function low(ev: PointerEvent, e: E['Device']) { if (!edits) return; drags = e; (ev.currentTarget as Element).setPointerCapture(ev.pointerId); ev.preventDefault(); }
  function goes(ev: PointerEvent) { if (!drags) return; const c = toHome(ev); if (c) { moved[drags.id] = { angle: null, label: null, ...locationOf(drags), floor, x: snap(c.x, home.width), y: snap(c.y, home.depth) }; } }
  function loose(ev: PointerEvent) { if (!drags) return; const e = drags; drags = null; const c = toHome(ev); if (c) move(e, c.x, c.y, 250); }
  function moveByKey(ev: KeyboardEvent, e: E['Device']) {
    const l = locationOf(e), d = ev.shiftKey ? 50 : 10;
    if (!edits || !l) return;
    // On screen the street is on the left: ← moves toward the street (more y), ↑ toward the outer wall (less x).
    const step = ({ ArrowLeft: [0, d], ArrowRight: [0, -d], ArrowUp: [-d, 0], ArrowDown: [d, 0] } as Record<string, number[]>)[ev.key];
    if (!step) return;
    ev.preventDefault();
    move(e, l.x + step[0]!, l.y + step[1]!, 700);
  }
  /** Audit: with the keyboard (no pointer), the device goes to the middle of the floor and its marker takes the focus, to move it with the arrows. */
  async function onCenter(e: E['Device']) {
    setting = null;
    move(e, home.width / 2, home.depth / 2, 0);
    await tick();
    document.querySelector<SVGElement>(`.editor [aria-label="${CSS.escape(tr('settings.moveN', { name: e.name }))}"]`)?.focus();
  }
  function touches(ev: MouseEvent) {
    const e = (rE.data ?? []).find((x) => x.id === setting);
    if (!e) return;
    const c = toHome(ev);
    setting = null;
    if (c) move(e, c.x, c.y, 0);
  }

  async function upload(ev: Event) {
    const i = ev.currentTarget as HTMLInputElement, a = i.files?.[0];
    i.value = '';
    error = '';
    if (!a) return;
    if (!TYPES.includes(a.type)) return void (error = tr('settings.onlyPngJpegSvg'));
    if (a.size > LIMIT) return void (error = tr('settings.imageOver2Mb'));
    busy = true;
    try {
      await request(api.PUT('/home/floors/{floor}/background', { params: { path: { floor } }, body: a as unknown as string, bodySerializer: (b: unknown) => b as Blob, headers: { 'content-type': 'application/octet-stream' } }));
      refresh('home');
      ui.notify(tr('settings.backgroundSet'));
    } catch (f) { failure(f); } finally { busy = false; }
  }
  const removeBackground = () => (ui.confirms = { title: tr('settings.removeBackground'), text: tr('settings.floorImageDeletedDevices'), button: tr('settings.removeBackground'), danger: true, run: async () => { await request(api.DELETE('/home/floors/{floor}/background', { params: { path: { floor } } })); refresh('home'); } });
  // Floors from scratch (contract 0.2): name, size in cm and position in the list. Up to 8.
  type Shape = { id: string | null; title: string; widthCm: number | null; depthCm: number | null; order: number };
  let shape = $state<Shape | null>(null), shapeError = $state('');
  const fresh = () => { shapeError = ''; shape = { id: null, title: '', widthCm: null, depthCm: null, order: floors.length }; };
  const edit = () => { const d = rP.data?.find((x) => x.id === floor); shapeError = ''; shape = { id: floor, title: floors.find((x) => x.id === floor)?.title ?? '', widthCm: d?.widthCm ?? home.width, depthCm: d?.depthCm ?? home.depth, order: floors.findIndex((x) => x.id === floor) }; };
  const measure = (v: number | null) => v != null && Number.isInteger(v) && v >= 100 && v <= 100000;
  async function redo(choose?: string) { await homeLayout.renew(); refresh('home'); round++; floor = choose && home.floors.some((p) => p.id === choose) ? choose : home.floors.some((p) => p.id === floor) ? floor : (home.floors[0]?.id ?? ''); }
  async function saveFloor(ev: SubmitEvent) {
    ev.preventDefault();
    const f = shape!;
    if (!f.title.trim()) return void (shapeError = tr('settings.giveName'));
    if (!measure(f.widthCm) || !measure(f.depthCm)) return void (shapeError = tr('settings.widthDepthWholeCm'));
    busy = true;
    try {
      const body = { title: f.title.trim(), order: f.order, widthCm: f.widthCm!, depthCm: f.depthCm! };
      const x = f.id ? await request(api.PUT('/home/floors/{floor}', { params: { path: { floor: f.id } }, body })) : await request(api.POST('/home/floors', { body }));
      shape = null;
      await redo(x.id);
    } catch (e) { shapeError = e instanceof Failure ? e.message : tr('settings.somethingWentWrong'); } finally { busy = false; }
  }
  const removeFloor = () => (ui.confirms = { title: tr('settings.removeNFloor', { floor: floors.find((x) => x.id === floor)?.title ?? floor }), text: tr('settings.floorBackgroundDeletedDevices'), button: tr('settings.removeFloor'), danger: true, run: async () => { await request(api.DELETE('/home/floors/{floor}', { params: { path: { floor } } })); refresh('inventory'); await redo(); } });
  async function importData(ev: Event) {
    const i = ev.currentTarget as HTMLInputElement, a = i.files?.[0];
    i.value = '';
    error = '';
    if (!a) return;
    let l: E['Floor'][];
    try { l = JSON.parse(await a.text()); } catch { return void (error = tr('settings.fileIsntPlanFloors')); }
    if (!Array.isArray(l) || !l.every((x) => x && typeof x.title === 'string')) return void (error = tr('settings.fileIsntPlanFloors'));
    // Audit F3: importing replaces every floor; say which ones before doing it.
    const now = floors.map((p) => p.title).join(', '), fresh = l.map((p) => p.title).join(', ');
    ui.confirms = { title: tr('settings.importPlan2'), text: floors.length ? tr('settings.currentFloorsReplacedFile', { now, new: fresh }) : tr('settings.fileFloorsSet', { new: fresh }), button: tr('settings.importPlan'), danger: floors.length > 0, run: () => applyFloorPlan(l) };
  }
  async function applyFloorPlan(l: E['Floor'][]) {
    busy = true;
    try {
      await request(api.POST('/home/floors/import', { body: l }));
      await homeLayout.renew();
      refresh('home');
      round++;
      floor = home.floors.some((p) => p.id === floor) ? floor : (home.floors[0]?.id ?? '');
      ui.notify(tr('settings.planImportedFloors', { n: home.floors.length }));
    } catch (f) { failure(f); } finally { busy = false; }
  }
</script>

<Title title={tr('settings.floorPlan')} note={edits ? tr('settings.perFloorUploadBackground') : tr('settings.eachFloorPlanAdministrator')}>
  {#snippet actions()}{#if imports}<label class="button" class:busy><Icon n="upload" t={18} /> {tr('settings.importPlan')}<input class="viewer-only" type="file" accept="application/json,.json" onchange={importData} disabled={busy} /></label>{/if}{/snippet}
</Title>
{#if error}<p class="field-error" role="alert">{error}</p>{/if}

{#key round}
  {#if !floors.length}
    <section class="floor-plan-empty">
      <h2>{tr('settings.noFloorPlanHouse')}</h2>
      <p>{imports ? tr('settings.createFirstFloorSize') : tr('settings.askAdministratorSetSettings')}</p>
      {#if builds}<button class="button main" onclick={fresh}>{tr('settings.createFirstFloor')}</button>{/if}
    </section>
  {:else}
    <div class="row head">
      <div class="row" role="group" aria-label={tr('settings.floor')}>{#each floors as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => { floor = p.id; setting = null; }}>{p.title}</button>{/each}</div>
      {#if builds}<div class="row"><button class="button small" onclick={fresh} disabled={floors.length >= 8} title={floors.length >= 8 ? tr('settings.up8Floors') : undefined}>{tr('settings.newFloor')}</button><button class="button small" onclick={edit}>{tr('settings.editFloor')}</button><button class="button small floorPlan" onclick={removeFloor}>{tr('settings.removeFloor')}</button></div>{/if}
      {#if up}
        <div class="row">
          <label class="button small" class:busy><Icon n="upload" t={16} /> {background ? tr('settings.changeBackground') : tr('settings.uploadBackground')}<input class="viewer-only" type="file" accept={TYPES.join(',')} onchange={upload} disabled={busy} /></label>
          {#if background}<button class="button small floorPlan" onclick={removeBackground}>{tr('settings.removeBackground')}</button>{/if}
        </div>
      {/if}
    </div>
    <p class="dim">{background ? tr('settings.backgroundKbStretchedFloor', { type: background.type.replace('image/', '').replace('+xml', '').toUpperCase(), kb: Math.ceil(background.bytes / 1024) }) : tr('settings.noBackgroundUploadImage')}</p>
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="editor" class:setting={!!setting} onclick={touches}>
      <FloorPlan {floor} role="group" label={tr('settings.floorPlan2', { floor: floors.find((p) => p.id === floor)?.title ?? floor })}>
        {#each inFloor as e (e.id)}{@const q = inFloorPlan(locationOf(e)!)}
          {#if edits}
            <g class="eq moves" transform="translate({q.x} {q.y})" role="button" tabindex="0" aria-label={tr('settings.moveN', { name: e.name })}
              onpointerdown={(ev) => low(ev, e)} onpointermove={goes} onpointerup={loose} onkeydown={(ev) => moveByKey(ev, e)}><circle r="22" /><text y="52">{e.name}</text></g>
          {:else}
            <g class="eq" transform="translate({q.x} {q.y})" role="img" aria-label={e.name}><circle r="22" /><text y="52">{e.name}</text></g>
          {/if}
        {/each}
      </FloorPlan>
    </div>
    {#if edits}
      <section class="tray">
        <h2>{tr('settings.devicesWithoutPlace', { n: noLocation.length })}</h2>
        {#if setting}<p class="warning-t">{tr('settings.tapPlanWhere')}</p>{/if}
        <ul>{#each noLocation as e (e.id)}<li><span>{e.name}</span><button class="button small" aria-pressed={setting === e.id} onclick={(ev) => (ev.detail === 0 ? void onCenter(e) : (setting = setting === e.id ? null : e.id))}>{tr('settings.putPlan')}</button></li>{:else}<li class="dim">{tr('settings.theyAllHavePlace')}</li>{/each}</ul>
        <p class="dim">{tr('settings.keyboardPickDeviceMove')}</p>
      </section>
    {/if}
  {/if}
{/key}

<Dialog open={!!shape} title={shape?.id ? tr('settings.editFloor') : tr('settings.newFloor')} width="30rem" onClose={() => (shape = null)}>
  {#if shape}
    <form class="floor-shape" novalidate onsubmit={saveFloor}>
      <label class="label">{tr('settings.floorName')} <input class="field" bind:value={shape.title} maxlength="40" required /></label>
      <div class="row"><label class="label">{tr('settings.widthCm')} <input class="field" type="number" min="100" max="100000" step="1" bind:value={shape.widthCm} required /></label><label class="label">{tr('settings.depthCm')} <input class="field" type="number" min="100" max="100000" step="1" bind:value={shape.depthCm} required /></label></div>
      <p class="dim">{tr('settings.floorSize11000')}</p>
      {#if floors.length > (shape.id ? 1 : 0)}<label class="label">{tr('settings.placeList')} <select class="field" bind:value={shape.order}>{#each Array.from({ length: floors.length + (shape.id ? 0 : 1) }, (_, i) => i) as i (i)}<option value={i}>{i + 1}</option>{/each}</select></label>{/if}
      {#if shapeError}<p class="field-error" role="alert">{shapeError}</p>{/if}
      <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={() => (shape = null)}>{tr('settings.cancel')}</button><button class="button main" disabled={busy}>{shape.id ? tr('settings.saveFloor') : tr('settings.createFloor')}</button></div>
    </form>
  {/if}
</Dialog>

<style>
  .head { justify-content: space-between; align-items: center; gap: 1rem; margin-bottom: 0.6rem; } .busy { opacity: 0.6; pointer-events: none; }
  .editor { margin: 1rem 0 2rem; border: 1px solid var(--edge); } .setting { cursor: crosshair; }
  .eq circle { fill: var(--light); stroke: #08080a; stroke-width: 5; } .eq text { fill: var(--t1); font-size: 30px; text-anchor: middle; paint-order: stroke; stroke: #08080a; stroke-width: 6px; }
  .moves { cursor: grab; touch-action: none; } .moves:focus-visible circle { stroke: var(--metal); stroke-width: 9; } .eq { outline: none; }
  .tray ul { display: grid; grid-template-columns: repeat(auto-fill, minmax(16rem, 1fr)); gap: 0.4rem 2rem; } .tray li { display: flex; justify-content: space-between; align-items: center; padding: 0.5rem 0; border-bottom: 1px solid var(--edge); }
  .floor-plan-empty { max-width: 40rem; padding: 3rem 0; } .floor-plan-empty h2 { margin-bottom: 1rem; } .floor-plan-empty .button { margin-top: 1rem; }
  .floor-shape { display: grid; gap: 1rem; } .floor-shape .row { gap: 1rem; } .floor-shape .row .label { flex: 1; }
</style>
