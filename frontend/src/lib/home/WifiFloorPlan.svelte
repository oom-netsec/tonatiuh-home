<script lang="ts">
  // Each floor with its devices and each access point's halo by its quality. Tapping an access point's figures filters the list.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { STATE } from '#lib/format';
  import { live } from '#lib/state/live.svelte';
  import { ICONS } from '#lib/components/icons';
  import { FLOORS } from './iso';
  import FloorPlan from './FloorPlan.svelte';
  import { roomsOf, inFloorPlan, stairsOf, names } from './floorPlan';
  let { aps, devices, ap = $bindable('') }: { aps: E['Ap'][]; devices: E['Device'][]; ap?: string } = $props();
  const stateOf = (e: E['Device']) => live.states.get(e.id) ?? e.state;
  const set = $derived(devices.filter((e) => e.location && e.stage !== 'retired'));
  const fromAp = $derived(new Map(aps.flatMap((a) => (a.device ? [[a.device, a] as const] : []))));
  const withAp = (p: string) => set.some((e) => e.location!.floor === p && fromAp.has(e.id));
  let chosen = $state<string | null>(null);
  const floor = $derived(chosen ?? FLOORS.find((p) => withAp(p.id))?.id ?? (FLOORS[0]?.id ?? ''));
  const here = $derived(set.filter((e) => e.location!.floor === floor));
  const site = $derived(new Map(here.map((e) => [e.id, inFloorPlan(e.location!)])));
  const text = (a: E['Ap']) => [`${a.name}: `, a.averageSignal == null ? tr('home.clients', { n: a.clients }) : tr('home.clientsSignalDbm', { n: a.clients, signal: a.averageSignal })] as const;
  // In a small drawing (iPad, phone) everything read or tapped is larger.
  let width = $state(0);
  const small = $derived(width > 0 && width < 1000), k = $derived(small ? 1.5 : 1);
  const icons = $derived(here.map((e) => { const q = site.get(e.id)!; return [q.x - 18 * k, q.y - 24 * k, q.x + 22 * k, q.y + 18 * k]; }));
  /** When small, the figures fit but not the words; the screen reader hears both. */
  const seen = (a: E['Ap']) => (small ? `${a.clients}${a.averageSignal == null ? '' : ` · ${a.averageSignal} dBm`}` : text(a)[1]);
  // An access point's figures always show: if there is no room nearby, the closest free spot.
  const FAR = Array.from({ length: 21 * 21 }, (_, n): [number, number] => [((n % 21) - 10) * 40, (Math.floor(n / 21) - 10) * 22]).sort((p, q) => Math.hypot(...p) - Math.hypot(...q));
  // Each label looks for a spot: below, above, to one side; never over another label or an icon. Access points pick first.
  const weight = (e: E['Device']) => (fromAp.has(e.id) ? 2 : ['down', 'warning'].includes(stateOf(e)) ? 1 : 0);
  type SetOf = { x: number; y: number; w: number; h: number; silent?: boolean };
  const labels = $derived.by(() => {
    const boxes: number[][] = [...names(roomsOf(floor), icons, small).map((n) => n.box), ...icons, ...(stairsOf(floor, small) ? [stairsOf(floor, small)!.box] : [])];
    const r = new Map<string, SetOf>();
    for (const e of [...here].sort((a, b) => weight(b) - weight(a))) {
      const a = fromAp.get(e.id), w = (a ? Math.max(seen(a).length, a.name.length + 1) * 8.6 + 20 : e.name.length * 8.9 + 8) * k, h = (a ? 46 : 20) * k, m = 22 * k, s = 28 * k, { x: cx, y: cy } = site.get(e.id)!;
      let best: SetOf = { x: cx, y: cy + 22 + h / 2, w, h }, worst = Infinity;
      for (const [dx, dy] of [...([[0, m + h / 2], [0, -s - h / 2], [m + 2 + w / 2, 0], [-m - 2 - w / 2, 0], [w / 2.4, m + h / 2], [-w / 2.4, m + h / 2], [w / 2.4, -s - h / 2], [-w / 2.4, -s - h / 2], [0, 2 * m + h / 2], [0, -2 * m - 6 - h / 2], [2 * m + w / 2, 26], [-2 * m - w / 2, 26], [0, 3 * m + h / 2], [0, -3 * m - h / 2], [w / 2, 3 * m + h / 2], [-w / 2, 3 * m + h / 2], [w / 2, -3 * m - h / 2], [-w / 2, -3 * m - h / 2], [-5 * m - w / 2, 0], [-5 * m - w / 2, -2 * m], [5 * m + w / 2, 0], [-7 * m - w / 2, 0], [-7 * m - w / 2, 2 * m]] as [number, number][]).slice(0, a ? undefined : 8), ...(a ? FAR : [])]) {
        const x = Math.max(w / 2 + 8, Math.min(1592 - w / 2, cx + dx)), y = Math.max(h / 2 + 8, Math.min(447 - h / 2, cy + dy)), c = [x - w / 2, y - h / 2, x + w / 2, y + h / 2];
        const over = boxes.reduce((s, b) => s + Math.max(0, Math.min(c[2]!, b[2]!) - Math.max(c[0]!, b[0]!)) * Math.max(0, Math.min(c[3]!, b[3]!) - Math.max(c[1]!, b[1]!)), 0);
        if (over < worst) { worst = over; best = { x, y, w, h }; }
        if (!over) break;
      }
      // A name that would overlap is hidden: it shows on hovering or focusing its marker. What needs attention and the access points always show.
      if (!a && worst > 60 && worst < Infinity && !['down', 'warning'].includes(stateOf(e))) { r.set(e.id, { ...best, silent: true }); continue; }
      boxes.push([best.x - w / 2, best.y - h / 2, best.x + w / 2, best.y + h / 2]);
      r.set(e.id, best);
    }
    return r;
  });
  const chooses = (n: string) => (ap = ap === n ? '' : n);
</script>

<div class="wifi-floor-plan">
  <div class="row floors" role="group" aria-label={tr('home.floor')}>{#each FLOORS as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => (chosen = p.id)}>{p.title}</button>{/each}
    <p class="legend">{#each [['good', tr('home.good')], ['regular', tr('home.fair')], ['bad', tr('home.poor')], ['no_signal', tr('home.signalNotMeasured')], ['no_clients', tr('home.noClients')]] as [k, t] (k)}<span class={k}><i></i>{t}</span>{/each}</p></div>
  <div class="box" class:small bind:clientWidth={width}>
    <FloorPlan {floor} label={tr('home.wiFiFloorPlan')} role="group" busy={icons} {small}>
      <defs>{#each ['good', 'regular', 'bad', 'no_signal', 'no_clients'] as k (k)}<radialGradient id="halo-{k}"><stop class="g {k}" offset="0" stop-opacity="0.5" /><stop class="g {k}" offset="0.6" stop-opacity="0.2" /><stop class="g {k}" offset="1" stop-opacity="0" /></radialGradient>{/each}</defs>
      {#each here as e (e.id)}{@const a = fromAp.get(e.id)}{@const q = site.get(e.id)!}{#if a}<circle data-grows="halo" class="halo {a.quality}" cx={q.x} cy={q.y} r="210" fill="url(#halo-{a.quality})" />{/if}{/each}
      {#each here as e (e.id)}{@const s = stateOf(e)}{@const q = site.get(e.id)!}
        <a href={e.streams.length ? '/cameras' : `/devices/${e.id}`} aria-label="{e.name}, {STATE[s].toLowerCase()}" class="eq {s}">
          <g transform={k === 1 ? undefined : `translate(${q.x} ${q.y}) scale(${k}) translate(${-q.x} ${-q.y})`}><circle cx={q.x} cy={q.y} r="17" /><path class="ico" transform="translate({q.x - 11} {q.y - 11}) scale(0.92)" d={ICONS[e.icon] ?? ICONS.device} /><path class="led" d="M{q.x + 14} {q.y - 22}l7 7-7 7-7-7z" /></g>
          {#if !fromAp.has(e.id)}{@const l = labels.get(e.id)!}<text class:silent={l.silent} x={l.x} y={l.y + 6 * k}>{e.name}</text>{/if}
        </a>
      {/each}
      {#each here as e (e.id)}{@const a = fromAp.get(e.id)}{#if a}{@const l = labels.get(e.id)!}{@const t = text(a)}
        <g class="figure" role="button" tabindex="0" aria-label={small ? `${t[0]}${seen(a)} (${t[1]})` : undefined} aria-pressed={ap === a.name} onclick={() => chooses(a.name)} onkeydown={(v) => { if (v.key === 'Enter' || v.key === ' ') { v.preventDefault(); chooses(a.name); } }}><rect x={l.x - l.w / 2} y={l.y - l.h / 2} width={l.w} height={l.h} /><text class="n" x={l.x} y={l.y - 4 * k}>{t[0]}</text><text x={l.x} y={l.y + 16 * k}>{seen(a)}</text></g>{/if}
      {/each}
    </FloorPlan>
  </div>
</div>

<style>
  .wifi-floor-plan { margin-bottom: 3rem; } .floors { margin-bottom: 1rem; } .box { border: 1px solid var(--edge); overflow-x: auto; }
  .legend { display: flex; flex-wrap: wrap; gap: 0.3rem 1.2rem; margin: 0 0 0 auto; font-size: 0.82rem; color: var(--t2); } .legend span { display: inline-flex; align-items: center; gap: 0.45rem; } .legend i { width: 0.7rem; height: 0.7rem; border-radius: 50%; background: currentColor; } .legend .good i { color: var(--ok); } .legend .regular i { color: var(--warning); } .legend .bad i { color: var(--down); } .legend .no_signal i { color: #8fa3b8; } .legend .no_clients i { color: var(--t3); }
  .g.good { stop-color: var(--ok); } .g.regular { stop-color: var(--warning); } .g.bad { stop-color: var(--down); } .g.no_signal { stop-color: #8fa3b8; } .g.no_clients { stop-color: var(--t3); }
  .halo { pointer-events: none; transform-box: fill-box; transform-origin: center; }
  .eq { cursor: pointer; outline: none; } .eq circle { fill: #0b0b0e; stroke: var(--edge-strong); stroke-width: 2; } .eq:hover circle, .eq:focus-visible circle { stroke: var(--light); stroke-width: 3; } .ico { fill: none; stroke: var(--metal); stroke-width: 1.7; }
  .led { fill: var(--t3); stroke: #08080a; stroke-width: 2; } .ok .led { fill: var(--ok); } .warning .led { fill: var(--warning); } .down .led { fill: var(--down); }
  text { fill: var(--t1); font: 500 17px var(--text-font); text-anchor: middle; paint-order: stroke; stroke: #0c0c0f; stroke-width: 4px; }
  .small text { font-size: 25px; } .small .figure text { font-size: 24px; } .silent { opacity: 0; } .eq:hover .silent, .eq:focus-visible .silent { opacity: 1; } .figure { cursor: pointer; outline: none; } .figure rect { fill: #08080a; stroke: var(--edge-strong); stroke-width: 1.5; } .figure .n { fill: var(--light); font-family: var(--headings); } .figure text { stroke: none; font-size: 16px; } .figure:hover rect, .figure:focus-visible rect { stroke: var(--deep); stroke-width: 2.5; } .figure[aria-pressed='true'] rect { stroke: var(--metal); stroke-width: 2.5; fill: #15130e; } .figure:focus-visible rect { stroke: var(--light); stroke-width: 4.5; }
  @media (max-width: 700px) { .box :global(.sheet) { width: 54rem; } }
</style>
