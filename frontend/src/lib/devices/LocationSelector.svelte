<script lang="ts">
  // Tap the floor plan to place the device; it can also be typed in cm.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { home, FLOORS } from '#lib/home/iso';
  import FloorPlan from '#lib/home/FloorPlan.svelte';
  import { fromHome, inFloorPlan, heading } from '#lib/home/floorPlan';
  let { location = $bindable(null), edits = true, name = tr('devices.device') }: { location?: E['Location'] | null; edits?: boolean; name?: string } = $props();
  const floor = $derived(location?.floor ?? (FLOORS[0]?.id ?? ''));
  let width = $state(0);
  const q = $derived(location && inFloorPlan(location));
  const snap = (v: number, max: number) => Math.round(Math.max(0, Math.min(max, v)) / 5) * 5;
  function put(c: Partial<E['Location']>) { location = { floor, x: 200, y: 400, angle: null, label: null, ...location, ...c }; }
  function touches(e: MouseEvent) {
    if (!edits) return;
    const svg = (e.currentTarget as HTMLElement).querySelector('svg');
    const m = svg?.getScreenCTM()?.inverse();
    if (!m) return;
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(m);
    const c = fromHome(p.x, p.y);
    put({ x: snap(c.x, home.width), y: snap(c.y, home.depth) });
  }
</script>

<div class="row floors" role="group" aria-label={tr('devices.floor')}>{#each FLOORS as p (p.id)}<button type="button" class="button small" aria-pressed={floor === p.id} disabled={!edits} onclick={() => put({ floor: p.id })}>{p.title}</button>{/each}</div>
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="floorPlan" class:edits onclick={touches} bind:clientWidth={width}>
  <FloorPlan {floor} small={width > 0 && width < 1000} busy={q ? [[q.x - 24, q.y - 24, q.x + 24, q.y + 24]] : []} label={tr('devices.floorPlanLocation', { name })}>
    {#if location && q}
      {#if location.angle != null}<path class="cone" transform="translate({q.x} {q.y}) rotate({heading(location.angle)})" d="M0 0L150 -80A170 170 0 0 1 150 80Z" />{/if}
      <path class="here" d="M{q.x} {q.y - 20}l20 20-20 20-20-20z" />
    {/if}
  </FloorPlan>
</div>
{#if edits}
  <div class="row cm">
    <label class="label">{tr('devices.acrossCm')} <input class="field" type="number" min="0" max={home.width} value={location?.x ?? ''} onchange={(e) => put({ x: snap(+e.currentTarget.value, home.width) })} /></label>
    <label class="label">{tr('devices.alongCm')} <input class="field" type="number" min="0" max={home.depth} value={location?.y ?? ''} onchange={(e) => put({ y: snap(+e.currentTarget.value, home.depth) })} /></label>
    <label class="label">{tr('devices.heading')} <input class="field" type="number" min="0" max="359" value={location?.angle ?? ''} placeholder={tr('devices.notApplicable')} onchange={(e) => put({ angle: e.currentTarget.value === '' ? null : +e.currentTarget.value })} /></label>
    {#if location}<button type="button" class="button small floor-plan-b" onclick={() => (location = null)}>{tr('devices.removeFloorPlan')}</button>{/if}
  </div>
{/if}

<style>
  .floors { margin-bottom: 0.8rem; } .floorPlan { border: 1px solid var(--edge); } .edits { cursor: crosshair; }
  .here { fill: var(--light); stroke: #08080a; stroke-width: 5; } .cone { fill: var(--metal); opacity: 0.2; }
  .cm { margin-top: 1rem; align-items: flex-end; } .cm .label { width: 9rem; } .floor-plan-b { border-color: transparent; }
</style>
