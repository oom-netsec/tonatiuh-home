<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { session } from '#lib/state/session.svelte';
    // The house in volume, without WebGL: three SVG sheets computed at build time and stacked. The camera is a transform.
  import type { E } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import { home, BOX, SEP, path, fraction, markSide, split, upload, type Site } from './iso';
  import { labels } from './labels';
  import Icon from '#lib/components/Icon.svelte';
  import Marker from './Marker.svelte';
  import Particles from './Particles.svelte';

  type State = E['Device']['state'];
  let { devices, links = [], traffic = [], stateOf, floor = $bindable(null), chosen = $bindable(null), noControls = false }:
    { devices: E['Device'][]; links?: E['Link'][]; traffic?: E['Summary']['traffic']; stateOf: (e: E['Device']) => State; floor?: string | null; chosen?: string | null; noControls?: boolean } = $props();

  const set = $derived(devices.filter((e) => e.location && e.stage !== 'retired'));
  const site = $derived(new Map<string, Site>(set.map((e) => [e.id, e.location as Site])));
  const routes = $derived(links.flatMap((l) => {
    const a = site.get(l.a.device), b = site.get(l.b.device);
    if (!a || !b) return [];
    const t = traffic.find((x) => x.link === l.id);
    return [{ id: l.id, a: l.a.device, b: l.b.device, type: l.type, path: path(a, b, l.type), enters: t?.inBps ?? 0, exits: t?.outBps ?? 0 }];
  }));
  const VB = `${BOX.x} ${BOX.y} ${BOX.width} ${BOX.height}`;
  const point = (q: [number, number]) => `${(q[0] * BOX.width + BOX.x).toFixed(1)} ${(q[1] * BOX.height + BOX.y).toFixed(1)}`;
  const stroke = (c: [number, number][]) => c.map((q, i) => `${i ? 'L' : 'M'}${point(q)}`).join('');

  // The camera flies to the floor: centres its sheet and zooms in.
  const ZOOM = 1.62;
  const camera = $derived.by(() => {
    if (!floor) return 'none';
    const [cx, cy] = fraction(floor, home.width / 2, home.depth / 2, 0);
    return `translate(${((0.5 - cx) * 100 * ZOOM).toFixed(2)}%, ${((0.5 - cy) * 100 * ZOOM).toFixed(2)}%) scale(${ZOOM})`;
  });
  function fly(id: string | null) { floor = id; chosen = null; level.animating(950); }
  function choose(e: E['Device']) { chosen = chosen === e.id ? null : e.id; }

  // Depth: each sheet shifts differently as the pointer moves. Mouse only, and no loop of its own.
  let box = $state<HTMLElement>();
  function moves(ev: PointerEvent) {
    if (ev.pointerType !== 'mouse' || !box || floor || level.noMotion) return;
    const r = box.getBoundingClientRect();
    const x = (ev.clientX - r.left) / r.width - 0.5, y = (ev.clientY - r.top) / r.height - 0.5;
    box.querySelectorAll<HTMLElement>('.sheet').forEach((l, i) => { l.style.transform = `translate(${(-x * (i - 1) * 9).toFixed(1)}px, ${(-y * (i - 1) * 6).toFixed(1)}px)`; });
  }
  function loose() { box?.querySelectorAll<HTMLElement>('.sheet').forEach((l) => { l.style.transform = ''; }); }
  $effect(() => { if (floor) loose(); });
  // Labels that fit without overlapping (when zoomed into a floor): those needing attention first.
  let width = $state(0), height = $state(0);
  const locations = $derived.by(() => {
    const q = set.map((e) => fraction(e.location!.floor, e.location!.x, e.location!.y));
    return floor || !width ? q : split(q.map(([x, y]) => [x * width, y * height]), markSide()).map(([x, y]): [number, number] => [x / width, y / height]);
  });
  // What needs attention first; for the whole house, only that.
  const WEIGHT = { down: 0, warning: 1, unknown: 3, ok: 4 } as const;
  const withLabel = $derived.by(() => {
    if (!width) return new Map<string, [number, number]>();
    const z = floor ? ZOOM : 1, rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const marks = set.flatMap((e, k) => {
      const s = stateOf(e), [x, y] = locations[k]!;
      return floor && e.location!.floor !== floor ? [] : [{ id: e.id, x: x * width * z, y: y * height * z, text: e.name, icon: s === 'down' || s === 'warning', weight: floor || WEIGHT[s] < 2 ? WEIGHT[s] : 9 }];
    });
    const sx = floor ? width : ((box?.clientWidth ?? width) - width) / 2, buttons = floor || noControls ? [] : home.floors.map((p): [number, number, number, number] => { const y = ((430 + upload(p.id) - BOX.y) / BOX.height) * height; return [width - rem * 8, y, width, y + rem * 2.8]; });
    return labels(marks, { radio: floor ? 17 : 11, rem, inside: floor ? [-1e6, -1e6, 1e6, 1e6] : [-sx, -20, width + sx, height + 20], busy: buttons });
  });
  const byFloor = (id: string) => set.filter((e) => e.location!.floor === id);
  const badStreams = (id: string) => byFloor(id).filter((e) => ['down', 'warning'].includes(stateOf(e))).length;
</script>

{#if !home.floors.length}
<!-- 0.2: without a floor plan, says how to add one. -->
<div class="no-floor-plan"><p>{tr('home.noFloorPlanHouse')}</p>{#if session.can('importFloors')}<a class="button" href="/settings/floor-plan">{tr('home.setUpPlan')}</a>{:else}<p class="dim">{tr('home.administratorSetsSettingsFloor')}</p>{/if}</div>
{:else}
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="home" class:near={floor} bind:this={box} onpointermove={moves} onpointerleave={loose}>
  <div class="camera" style:--ratio={BOX.width / BOX.height} style:transform={camera} bind:clientWidth={width} bind:clientHeight={height}>
    {#each home.floors as p, i (p.id)}
      <div class="sheet" class:far={floor && floor !== p.id} class:abierta={floor === p.id}>
        <svg viewBox={VB} aria-hidden="true" class="born" style:animation-delay="{i * 70}ms">
          {#if i === 0}<defs>
            <linearGradient id="g-losa" x1="1" y1="0" x2="0" y2="1"><stop offset="0" class="l0" /><stop offset="0.55" class="l1" /><stop offset="1" class="l2" /></linearGradient>
            <linearGradient id="g-muro-h" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="h0" /><stop offset="1" class="h1" /></linearGradient>
            <linearGradient id="g-muro-v" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="v0" /><stop offset="1" class="v1" /></linearGradient>
            <linearGradient id="g-filo" x1="0" y1="1" x2="1" y2="0"><stop offset="0" class="f2" /><stop offset="0.3" class="f1" /><stop offset="0.52" class="f0" /><stop offset="0.8" class="f1" /><stop offset="1" class="f2" /></linearGradient>
          </defs>{/if}
          <g transform="translate(0 {-i * SEP})">
            <path class="shadow" d={p.shadow} />
            {#each p.rim as c (c)}<path class="rim" d={c} />{/each}
            <path class="slab" d={p.slab} />
            {#each p.rooms as c, ci (ci)}<path class="room" class:open={c.open} d={c.d} />{/each}
            {#each p.steps as e, k (k)}<path class="step" d={e} />{/each}
            <path class="outline" d={p.outline} />
            {#each p.wallSegments as m, k (k)}<path class="wallSegment {m.face}" class:ext={m.ext} d={m.d} /><path class="ridge" class:ext={m.ext} d={m.edge} />{/each}
            {#each p.beams as v, k (k)}<path class="beam" d={v} />{/each}
            <path class="slab-edge" d={p.edge} />
            {#if floor === p.id}{#each p.rooms as c, ci (ci)}<text class="name" x={c.cx} y={c.cy}>{c.name}</text>{/each}{/if}
          </g>
        </svg>
      </div>
    {/each}

    <svg class="cables" viewBox={VB} aria-hidden="true">
      {#each routes as r (r.id)}
        {#if r.type === 'cable' || (chosen && (r.a === chosen || r.b === chosen))}
          <path d={stroke(r.path)} class="cable" class:wifi={r.type === 'wifi'} class:live={chosen && (r.a === chosen || r.b === chosen)} />
        {/if}
      {/each}
    </svg>

    <Particles {routes} still={!!floor} />

    {#each set as e, k (e.id)}
      {@const [x, y] = locations[k]!}
      {@const s = stateOf(e)}
      {@const own = !floor || floor === e.location!.floor}
      <div class="site" class:away={!own} style:left="{(x * 100).toFixed(3)}%" style:top="{(y * 100).toFixed(3)}%">
        <div class="against" style:transform="scale({floor ? (1 / ZOOM).toFixed(3) : 1})">
          <Marker {e} {s} near={!!floor} chosen={chosen === e.id} side={withLabel.get(e.id)} tab={own && !noControls} onTouch={() => choose(e)} />
        </div>
      </div>
    {/each}

    {#if !noControls}
      {#each home.floors as p (p.id)}
        {#if !floor}
          <button class="floor" style:top="{(((430 + upload(p.id) - BOX.y) / BOX.height) * 100).toFixed(2)}%" onclick={() => fly(p.id)}>
            <b>{p.title}</b><span>{tr('home.devices2', { n: byFloor(p.id).length })}{badStreams(p.id) ? tr('home.view', { id: badStreams(p.id) }) : ''}</span>
          </button>
        {/if}
      {/each}
    {/if}
  </div>
  {#if floor && !noControls}
    <div class="controls">
      {#each home.floors as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => fly(p.id)}>{p.title}</button>{/each}
      <button class="button small" onclick={() => fly(null)}><Icon n="frame" t={16} /> {tr('home.wholeHouse')}</button>
    </div>
  {/if}
</div>
{/if}

<style>
  .no-floor-plan { display: grid; place-content: center; justify-items: center; gap: 1rem; min-height: 16rem; height: 100%; text-align: center; padding: 2rem; } .no-floor-plan p { max-width: 26rem; margin: 0; }
  .home { position: relative; width: 100%; height: 100%; container-type: size; display: grid; place-items: center; }
  /* the model's box: BOX in iso.ts */
  .camera { position: relative; aspect-ratio: var(--ratio); width: min(100cqw, calc(100cqh * var(--ratio))); transition: transform 900ms var(--ease); }
  .sheet { position: absolute; inset: 0; pointer-events: none; transition: transform 620ms var(--ease), opacity 620ms var(--ease); }
  .far { opacity: 0.06; }
  svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
  .born { animation: posa 540ms var(--ease) backwards; }
  @keyframes posa { from { opacity: 0; transform: translateY(-5%); } }

  .l0 { stop-color: #222126; } .l1 { stop-color: #17161a; } .l2 { stop-color: #0e0e11; }
  .h0 { stop-color: #37343a; stop-opacity: 0.94; } .h1 { stop-color: #17161a; stop-opacity: 0.9; }
  .v0 { stop-color: #232227; stop-opacity: 0.94; } .v1 { stop-color: #0f0f12; stop-opacity: 0.92; }
  .f0 { stop-color: var(--light); } .f1 { stop-color: var(--metal); } .f2 { stop-color: var(--ember); }
  .shadow { fill: #000; opacity: 0.5; }
  .slab { fill: url(#g-losa); }
  .rim { fill: #050506; }
  .room { fill: none; stroke: #2a282c; stroke-width: 1.2; }
  .room.open { fill: rgb(255 244 207 / 0.022); }
  .outline { fill: none; stroke: var(--ember); stroke-width: 1.6; opacity: 0.8; }
  .wallSegment.h { fill: url(#g-muro-h); } .wallSegment.v { fill: url(#g-muro-v); }
  .ridge { fill: none; stroke: #4b4640; stroke-width: 1.6; }
  .ridge.ext { stroke: var(--deep); stroke-width: 2.2; }
  .step { fill: none; stroke: #3f3b38; stroke-width: 2; }
  .beam { fill: none; stroke: var(--ember); stroke-width: 5; opacity: 0.85; }
  .slab-edge { fill: none; stroke: url(#g-filo); stroke-width: 4; }
  .name { fill: var(--t2); font: 400 19px var(--text-font); text-anchor: middle; }
  .cable { fill: none; stroke: var(--deep); stroke-width: 2; opacity: 0.3; }
  .cable.live { stroke: var(--light); opacity: 0.95; stroke-width: 3; }
  .cable.wifi { stroke-dasharray: 4 9; }
  .near .cables { opacity: 0.35; } .cables { pointer-events: none; transition: opacity 620ms var(--ease); }

  .site { position: absolute; width: 0; height: 0; transition: opacity 500ms var(--ease); }
  .site.away { opacity: 0; pointer-events: none; visibility: hidden; }
  .against { transition: transform 900ms var(--ease); }
  .floor { position: absolute; right: 0; display: grid; justify-items: end; line-height: 1.3; padding: 0.2rem 0 0.2rem 0.5rem; border: 0; background: none; cursor: pointer; text-align: right; white-space: nowrap; }
  .floor b { font: 400 1.02rem var(--headings); color: var(--t1); } .floor span { font-size: 0.78rem; color: var(--t2); }
  .floor:hover b { color: var(--light); }
  .controls { position: absolute; left: 50%; bottom: 0; translate: -50% 0; display: flex; justify-content: center; gap: 0.5rem; padding: 0.5rem; background: #08080a; }
  @container (max-width: 560px) { .floor span { display: none; } .floor b { font-size: 0.84rem; }  .controls { flex-wrap: wrap; width: 100%; } }
</style>
