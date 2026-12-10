<script lang="ts">
  // Línea con cruz y dato exacto al pasar o con las flechas. Un solo eje. La tabla de abajo dice lo mismo en texto.
  import { value } from '#lib/language/values';
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { moment, num } from '#lib/format';
  import { autoAxis, strokes } from './chart';

  let { series, height = 11, band = true, scale = (v: number) => v, unit, decimals = 1, range, guides = [] }:
    { series: { name: string; series: E['Series']; unit?: string }[]; /** Eje fijo [mínimo, máximo]; sin él va de cero a lo más alto */ range?: [number, number]; guides?: number[]; height?: number; band?: boolean; scale?: (v: number) => number; unit?: string; decimals?: number } = $props();
  const conv = (s: E['Series']): E['Point'][] => s.points.map((p) => ({ t: p.t, v: p.v === null ? null : scale(p.v), min: p.min === null ? null : scale(p.min), max: p.max === null ? null : scale(p.max) }));
  const data = $derived(series.map((s) => ({ name: s.name, points: conv(s.series), u: value(s.unit ?? unit ?? s.series.unit) })));
  const u = $derived(data.every((d) => d.u === data[0]?.u) ? (data[0]?.u ?? '') : '');
  // todos los momentos de todas las series: el núcleo manda tramos y no coinciden entre sí
  const base = $derived([...new Set(data.flatMap((d) => d.points.map((p) => p.t)))].sort((a, b) => new Date(a).getTime() - new Date(b).getTime()).map((t) => ({ t, ms: new Date(t).getTime() })));
  const timings = $derived(data.map((d) => d.points.map((p) => new Date(p.t).getTime())));
  /** Lo que valía esa serie en ese momento: su último punto hasta entonces */
  function en(k: number, ms: number): E['Point'] | null { const l = timings[k]!; let a = 0, z = l.length; while (a < z) { const m = (a + z) >> 1; if (l[m]! <= ms) a = m + 1; else z = m; } return data[k]!.points[a - 1] ?? null; }
  const since = $derived(base[0]?.ms ?? 0), until = $derived(base.at(-1)?.ms ?? 1);
  const axis = $derived(range ?? autoAxis(data.flatMap((d) => d.points.flatMap((p) => [p.v ?? 0, ...(band && data.length === 1 ? [p.max ?? 0, p.min ?? 0] : [])]))));
  const depth = $derived(axis[0]), t = $derived(axis[1] - axis[0]);
  const curves = $derived(data.map((d) => strokes(depth ? d.points.map((p) => ({ ...p, v: p.v === null ? null : Math.max(0, p.v - depth), min: p.min === null ? null : Math.max(0, p.min - depth), max: p.max === null ? null : Math.max(0, p.max - depth) })) : d.points, since, until, t)));
  const height100 = (v: number) => (1 - Math.max(0, Math.min(1, (v - depth) / t))) * 100;
  const there = $derived(data.some((d) => d.points.some((p) => p.v !== null)));
  /** La última lectura de cada serie: ahí termina su trazo */
  const last = $derived(data.map((d, k) => { for (let n = d.points.length - 1; n >= 0; n--) { const v = d.points[n]!.v; if (v !== null) return { v, x: (timings[k]![n]! - since) / Math.max(1, until - since) }; } return null; }));
  let i = $state<number | null>(null);
  const frac = $derived(i === null || !base[i] ? 0 : (base[i]!.ms - since) / Math.max(1, until - since));
  const marks = $derived([0, 0.25, 0.5, 0.75, 1].map((f) => ({ f, t: since + (until - since) * f })));

  function moves(e: PointerEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const ms = since + ((e.clientX - r.left) / r.width) * (until - since);
    let a = 0, z = base.length - 1;
    while (a < z) { const m = (a + z) >> 1; if (base[m]!.ms < ms) a = m + 1; else z = m; }
    i = a > 0 && ms - base[a - 1]!.ms < base[a]!.ms - ms ? a - 1 : a;
  }
  function moveByKey(e: KeyboardEvent) {
    const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!d) return;
    e.preventDefault();
    i = Math.max(0, Math.min(base.length - 1, (i ?? base.length - 1) + d));
  }
  const summary = $derived(data.map((d) => { const v = d.points.flatMap((p) => (p.v === null ? [] : [p.v])); return v.length ? tr('common.last', { name: d.name, v2: num(Math.min(...v), decimals), v3: num(Math.max(...v), decimals), u: d.u, v: num(v[v.length - 1], decimals), v4: d.points.at(-1)!.v === null ? tr('common.noDataSince', { v1: moment(d.points.findLast((p) => p.v !== null)!.t) }) : '' }) : tr('common.noData2', { name: d.name }); }).join('. '));
</script>

<figure>
  {#if data.length > 1}<figcaption>{#each data as d, k (k)}<span class="legend s{k}"><i></i>{d.name}</span>{/each}</figcaption>{/if}
  {#if !there}<p class="empty">{tr('common.noDataPeriod')}</p>{:else}
    <div class="box-axis" style:height="{height}rem">
      <div class="ejes" aria-hidden="true">{#each [1, 0.5, 0] as f (f)}<span style:top="{(1 - f) * 100}%">{num(depth + t * f, t < 10 ? 1 : 0)}{f === 1 ? ` ${u}` : ''}</span>{/each}</div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
      <div class="floorPlan" role="img" aria-label={summary} tabindex="0" onpointermove={moves} onpointerdown={moves} onpointerleave={() => (i = null)} onkeydown={moveByKey} onblur={() => (i = null)}>
        <svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
          {#each [0, 50, 100] as y (y)}<line x1="0" x2="1000" y1={y} y2={y} class="guide" />{/each}
          {#each guides as g (g)}<line x1="0" x2="1000" y1={height100(g)} y2={height100(g)} class="guide threshold" />{/each}
        </svg>
        <div class="traces" data-traces><svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
          {#if band && data.length === 1}<path d={curves[0]!.band} class="band" />{/if}
          {#each curves as c, k (k)}<path d={c.line} class="line s{k}" />{/each}
        </svg></div>
        {#each last as u, k (k)}{#if u}<div class="pt end s{k}" style:left="{u.x * 100}%" style:top="{height100(u.v)}%"></div>{/if}{/each}
        {#if i !== null && base[i]}
          <div class="cross" style:left="{frac * 100}%"></div>
          {#each data as _d, k (k)}{@const p = en(k, base[i]!.ms)}{#if p && p.v !== null}<div class="pt s{k}" style:left="{frac * 100}%" style:top="{height100(p.v)}%"></div>{/if}{/each}
          <div class="bubble" class:left={frac > 0.6} style:left="{frac * 100}%">
            <b>{moment(base[i]!.t)}</b>
            {#each data as d, k (k)}{@const p = en(k, base[i]!.ms)}<span class="legend s{k}">{#if data.length > 1}<i></i>{d.name}{/if} <span class="nums">{p?.v == null ? tr('common.noData') : `${num(p.v, decimals)} ${d.u}`}</span></span>{/each}
          </div>
        {/if}
      </div>
      <div class="timings" aria-hidden="true">{#each marks as m (m.f)}<span style:left="{m.f * 100}%" class:main={m.f === 0} class:last={m.f === 1}>{moment(m.t)}</span>{/each}</div>
    </div>
  {/if}
</figure>

<style>
  figure { margin: 0; container-type: inline-size; }
  @container (max-width: 36rem) { .timings span:nth-child(even) { display: none; } }
  figcaption { display: flex; flex-wrap: wrap; gap: 0.3rem 1.4rem; margin-bottom: 1.7rem; font-size: 0.85rem; color: var(--t2); }
  .legend { display: inline-flex; align-items: center; gap: 0.5rem; } .legend i { width: 1rem; height: 2px; background: var(--metal); } .legend.s1 i { background: #8fa3b8; } .legend.s2 i { background: #b5654a; } .legend.s3 i { background: #5f9e8f; }
  .box-axis { position: relative; margin: 1.7rem 0 2rem 3.4rem; }
  .ejes span { position: absolute; right: calc(100% + 0.7rem); translate: 0 -50%; font-size: 0.75rem; color: var(--t3); white-space: nowrap; font-variant-numeric: tabular-nums; }
  .ejes span:first-child { right: auto; left: -3.4rem; translate: 0 -135%; }
  .floorPlan { position: relative; height: 100%; touch-action: pan-y; cursor: crosshair; }
  svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
  .traces { position: absolute; inset: -4px 0; overflow: hidden; } .traces svg { inset: 4px 0; height: calc(100% - 8px); } .end { width: 6px; height: 6px; margin: -3px; pointer-events: none; }
  .guide { stroke: var(--filo); vector-effect: non-scaling-stroke; }
  .line { fill: none; stroke: var(--metal); stroke-width: 2; stroke-linejoin: round; vector-effect: non-scaling-stroke; } .line.s1 { stroke: #8fa3b8; } .line.s2 { stroke: #b5654a; stroke-dasharray: 7 3; } .line.s3 { stroke: #5f9e8f; stroke-dasharray: 2 3; } .threshold { stroke: var(--filo-fuerte); stroke-dasharray: 4 4; }
  .band { fill: var(--metal); opacity: 0.1; }
  .cross { position: absolute; top: 0; bottom: 0; width: 1px; background: var(--t3); }
  .pt { position: absolute; width: 10px; height: 10px; margin: -5px; border-radius: 50%; background: var(--luz); box-shadow: 0 0 0 2px var(--fondo); } .pt.s1 { background: #8fa3b8; } .pt.s2 { background: #b5654a; } .pt.s3 { background: #5f9e8f; }
  .bubble { position: absolute; z-index: 2; bottom: calc(100% - 2.2rem); margin-left: 0.8rem; display: grid; gap: 0.15rem; padding: 0.55rem 0.8rem; border: 1px solid var(--filo-fuerte); background: var(--fondo-2); font-size: 0.82rem; white-space: nowrap; pointer-events: none; }
  .bubble.left { translate: -100% 0; margin-left: -0.8rem; } .bubble b { font-weight: 500; color: var(--t2); }
  .timings span { position: absolute; top: calc(100% + 0.55rem); translate: -50% 0; font-size: 0.75rem; color: var(--t3); white-space: nowrap; }
  .timings .main { translate: 0 0; } .timings .last { translate: -100% 0; }
  @media (max-width: 700px) { .timings span:nth-child(even) { display: none; } }
</style>
