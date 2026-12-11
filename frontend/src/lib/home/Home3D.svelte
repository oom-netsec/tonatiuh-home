<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { onMount } from 'svelte';
  import type { E } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import { live } from '#lib/state/live.svelte';
  import { session } from '#lib/state/session.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { create, webglWorks, type Path } from './scene';
  import { home, markSide, split, type Site } from './iso';
  import { labels } from './labels';
  import IsoHome from './IsoHome.svelte';
  import Marker from './Marker.svelte';

  type State = E['Device']['state'];
  let { devices, links = [], traffic = [], stateOf, floor = $bindable(null), chosen = $bindable(null), noControls = false }:
    { devices: E['Device'][]; links?: E['Link'][]; traffic?: E['Summary']['traffic']; stateOf: (e: E['Device']) => State; floor?: string | null; chosen?: string | null; noControls?: boolean } = $props();
  let canvas = $state<HTMLCanvasElement>(), box = $state<HTMLElement>(), failure = $state(false);
  let s = $state.raw<ReturnType<typeof create> | null>(null);
  const set = $derived(devices.filter((e) => e.location && e.stage !== 'retired'));
  const routes = $derived.by(() => {
    const site = new Map(set.map((e) => [e.id, e.location as Site]));
    return links.flatMap((l): Path[] => { const a = site.get(l.a.device), b = site.get(l.b.device), t = traffic.find((x) => x.link === l.id); return a && b ? [{ a, b, cable: l.type === 'cable', enters: t?.inBps ?? 0, exits: t?.outBps ?? 0 }] : []; });
  });
  const marks = new Map<string, HTMLElement>(), captions = new Map<string, HTMLElement>();
  let sides = $state.raw(new Map<string, [number, number]>());
  const WEIGHT = { down: 0, warning: 1, unknown: 3, ok: 4 } as const;
  /** Labels that don't overlap; recomputed every frame and only repainted if one switched sides. */
  function arranges(q: [number, number][]) {
    const marks = set.flatMap((e, k) => { const st = stateOf(e); return floor && e.location!.floor !== floor ? [] : [{ id: e.id, x: q[k]![0], y: q[k]![1], text: e.name, icon: st === 'down' || st === 'warning', weight: floor || WEIGHT[st] < 2 ? WEIGHT[st] : 9 }]; });
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize), w = box!.clientWidth, h = box!.clientHeight;
    const n = labels(marks, { radio: floor ? 17 : 11, rem, inside: floor ? [-1e6, -1e6, 1e6, 1e6] : [0, -20, w, h + 20], busy: noControls || floor ? [] : buttons });
    if (n.size !== sides.size || [...n].some(([k, v]) => v.join() !== sides.get(k)?.join())) sides = n;
  }
  let buttons: [number, number, number, number][] = [];
  const pastes = (m: Map<string, HTMLElement>, id: string) => (el: HTMLElement) => { m.set(id, el); s?.size(box!.clientWidth, box!.clientHeight); return () => { m.delete(id); }; };

  onMount(() => {
    if (!canvas || !box) return;
    let x: ReturnType<typeof create>;
    try {
      x = create(canvas, {
        animating: (ms) => level.animating(ms),
        lost: () => { failure = true; level.no3d(); },
        frame: (pr) => {
          const q = set.map((e) => pr(e.location as Site)), q2 = floor ? q : split(q, markSide());
          set.forEach((e, i) => { const el = marks.get(e.id); if (el) el.style.transform = `translate(${q2[i]![0].toFixed(1)}px, ${q2[i]![1].toFixed(1)}px)`; });
          for (const p of home.floors) { const el = captions.get(p.id); if (el) { const [a, b] = pr({ floor: p.id, x: home.width, y: 0 }, -150); el.style.transform = `translate(${a.toFixed(1)}px, ${b.toFixed(1)}px)`; } }
          buttons = home.floors.map((p) => { const [a, b] = pr({ floor: p.id, x: home.width, y: 0 }, -150); return [a - 90, b, a + 40, b + 46]; });
          arranges(q2);
        },
      });
    } catch { failure = true; level.no3d(); return; }
    if (level.fixed === 'auto' && !webglWorks(x.render)) { x.release(); failure = true; level.no3d(); return; }
    s = x;
    const or = new ResizeObserver(() => x.size(box!.clientWidth, box!.clientHeight));
    or.observe(box);
    const wave = () => { if (!floor) x.wave(routes); };
    const t = setTimeout(wave, 1300), not = [live.al('traffic', wave), live.al('summary', wave)];
    return () => { clearTimeout(t); not.forEach((f) => f()); or.disconnect(); s = null; x.release(); };
  });
  $effect(() => { void session.data?.preferences.theme; if (!s) return; const c = getComputedStyle(document.documentElement), v = (k: string) => c.getPropertyValue(k).trim(); s.colors({ light: v('--light'), metal: v('--metal'), deep: v('--deep') }); });
  $effect(() => { const p = floor; s?.fly(p); });

  let grab: { x: number; y: number; id: number } | null = null;
  function low(e: PointerEvent) { if ((e.target as Element).closest('button') || noControls) return; grab = { x: e.clientX, y: e.clientY, id: e.pointerId }; }
  function moves(e: PointerEvent) {
    if (!grab || grab.id !== e.pointerId) return;
    const dx = e.clientX - grab.x, dy = e.clientY - grab.y;
    if (e.pointerType === 'touch' && Math.abs(dy) > Math.abs(dx) * 1.2) { grab = null; return; } // vertical with a finger: it is scrolling the page
    box?.setPointerCapture(e.pointerId);
    grab = { x: e.clientX, y: e.clientY, id: e.pointerId };
    s?.rotate(dx, e.pointerType === 'touch' ? 0 : dy);
  }
  const count = (id: string) => set.filter((e) => e.location!.floor === id).length;
</script>

{#if failure}
  <IsoHome {devices} {links} {traffic} {stateOf} {noControls} bind:floor bind:chosen />
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="home" bind:this={box} onpointerdown={low} onpointermove={moves} onpointerup={() => (grab = null)} onpointercancel={() => (grab = null)} ondblclick={() => s?.center()}>
    <canvas bind:this={canvas} aria-hidden="true"></canvas>
    {#each set as e (e.id)}
      {@const st = stateOf(e)}
      {@const own = !floor || floor === e.location!.floor}
      <div class="site" class:away={!own} {@attach pastes(marks, e.id)}><Marker {e} s={st} near={!!floor} chosen={chosen === e.id} side={sides.get(e.id)} tab={own && !noControls} onTouch={() => (chosen = chosen === e.id ? null : e.id)} /></div>
    {/each}
    {#if !noControls && !floor}
      {#each home.floors as p (p.id)}<div class="site" {@attach pastes(captions, p.id)}><button class="floor" onclick={() => { chosen = null; floor = p.id; }}><b>{p.title}</b><span>{tr('home.devices', { id: count(p.id) })}</span></button></div>{/each}
    {/if}
    {#if floor && !noControls}
      <div class="controls">{#each home.floors as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => { chosen = null; floor = p.id; }}>{p.title}</button>{/each}<button class="button small" onclick={() => { chosen = null; floor = null; }}><Icon n="frame" t={16} /> {tr('home.wholeHouse')}</button></div>
    {/if}
  </div>
{/if}

<style>
  .home { position: relative; width: 100%; height: 100%; container-type: size; touch-action: pan-y; cursor: grab; } .home:active { cursor: grabbing; }
  canvas { position: absolute; top: 0; left: -28%; width: 156%; height: 100%; pointer-events: none; } /* EDGE in scene.ts */
  .site { position: absolute; left: 0; top: 0; width: 0; height: 0; } .away { display: none; }
  .floor { position: absolute; right: -2.4rem; top: 0; display: grid; justify-items: end; line-height: 1.3; padding: 0.2rem 0; border: 0; background: none; cursor: pointer; text-align: right; white-space: nowrap; } .floor b { font: 400 1.02rem var(--headings); } .floor span { font-size: 0.78rem; color: var(--t2); } .floor:hover b { color: var(--light); }
  .controls { position: absolute; left: 50%; bottom: 0; translate: -50% 0; display: flex; gap: 0.5rem; padding: 0.5rem; background: #08080a; }
  @container (max-width: 560px) { .floor span { display: none; } .controls { flex-wrap: wrap; width: 100%; } }
</style>
