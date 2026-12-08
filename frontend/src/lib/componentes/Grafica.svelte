<script lang="ts">
  // Línea con cruz y dato exacto al pasar o con las flechas. Un solo eje. La tabla de abajo dice lo mismo en texto.
  import { valor } from '#lib/idioma/valores';
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { momento, num } from '#lib/formato';
  import { ejeAuto, trazos } from './grafica';

  let { series, alto = 11, banda = true, escala = (v: number) => v, unidad, decimales = 1, rango, guias = [] }:
    { series: { nombre: string; serie: E['Serie']; unidad?: string }[]; /** Eje fijo [mínimo, máximo]; sin él va de cero a lo más alto */ rango?: [number, number]; guias?: number[]; alto?: number; banda?: boolean; escala?: (v: number) => number; unidad?: string; decimales?: number } = $props();
  const conv = (s: E['Serie']): E['Punto'][] => s.puntos.map((p) => ({ t: p.t, v: p.v === null ? null : escala(p.v), min: p.min === null ? null : escala(p.min), max: p.max === null ? null : escala(p.max) }));
  const datos = $derived(series.map((s) => ({ nombre: s.nombre, puntos: conv(s.serie), u: valor(s.unidad ?? unidad ?? s.serie.unidad) })));
  const u = $derived(datos.every((d) => d.u === datos[0]?.u) ? (datos[0]?.u ?? '') : '');
  // todos los momentos de todas las series: el núcleo manda tramos y no coinciden entre sí
  const base = $derived([...new Set(datos.flatMap((d) => d.puntos.map((p) => p.t)))].sort((a, b) => new Date(a).getTime() - new Date(b).getTime()).map((t) => ({ t, ms: new Date(t).getTime() })));
  const tiempos = $derived(datos.map((d) => d.puntos.map((p) => new Date(p.t).getTime())));
  /** Lo que valía esa serie en ese momento: su último punto hasta entonces */
  function en(k: number, ms: number): E['Punto'] | null { const l = tiempos[k]!; let a = 0, z = l.length; while (a < z) { const m = (a + z) >> 1; if (l[m]! <= ms) a = m + 1; else z = m; } return datos[k]!.puntos[a - 1] ?? null; }
  const desde = $derived(base[0]?.ms ?? 0), hasta = $derived(base.at(-1)?.ms ?? 1);
  const eje = $derived(rango ?? ejeAuto(datos.flatMap((d) => d.puntos.flatMap((p) => [p.v ?? 0, ...(banda && datos.length === 1 ? [p.max ?? 0, p.min ?? 0] : [])]))));
  const fondo = $derived(eje[0]), t = $derived(eje[1] - eje[0]);
  const curvas = $derived(datos.map((d) => trazos(fondo ? d.puntos.map((p) => ({ ...p, v: p.v === null ? null : Math.max(0, p.v - fondo), min: p.min === null ? null : Math.max(0, p.min - fondo), max: p.max === null ? null : Math.max(0, p.max - fondo) })) : d.puntos, desde, hasta, t)));
  const alto100 = (v: number) => (1 - Math.max(0, Math.min(1, (v - fondo) / t))) * 100;
  const hay = $derived(datos.some((d) => d.puntos.some((p) => p.v !== null)));
  /** La última lectura de cada serie: ahí termina su trazo */
  const ultimos = $derived(datos.map((d, k) => { for (let n = d.puntos.length - 1; n >= 0; n--) { const v = d.puntos[n]!.v; if (v !== null) return { v, x: (tiempos[k]![n]! - desde) / Math.max(1, hasta - desde) }; } return null; }));
  let i = $state<number | null>(null);
  const frac = $derived(i === null || !base[i] ? 0 : (base[i]!.ms - desde) / Math.max(1, hasta - desde));
  const marcas = $derived([0, 0.25, 0.5, 0.75, 1].map((f) => ({ f, t: desde + (hasta - desde) * f })));

  function mueve(e: PointerEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const ms = desde + ((e.clientX - r.left) / r.width) * (hasta - desde);
    let a = 0, z = base.length - 1;
    while (a < z) { const m = (a + z) >> 1; if (base[m]!.ms < ms) a = m + 1; else z = m; }
    i = a > 0 && ms - base[a - 1]!.ms < base[a]!.ms - ms ? a - 1 : a;
  }
  function tecla(e: KeyboardEvent) {
    const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!d) return;
    e.preventDefault();
    i = Math.max(0, Math.min(base.length - 1, (i ?? base.length - 1) + d));
  }
  const resumen = $derived(datos.map((d) => { const v = d.puntos.flatMap((p) => (p.v === null ? [] : [p.v])); return v.length ? di('comun.ultimo', { nombre: d.nombre, v2: num(Math.min(...v), decimales), v3: num(Math.max(...v), decimales), u: d.u, v: num(v[v.length - 1], decimales), v4: d.puntos.at(-1)!.v === null ? di('comun.sinDatoDesde', { v1: momento(d.puntos.findLast((p) => p.v !== null)!.t) }) : '' }) : di('comun.sinDatos', { nombre: d.nombre }); }).join('. '));
</script>

<figure>
  {#if datos.length > 1}<figcaption>{#each datos as d, k (d.nombre)}<span class="leyenda s{k}"><i></i>{d.nombre}</span>{/each}</figcaption>{/if}
  {#if !hay}<p class="vacio">{di('comun.sinDatosEsteRato')}</p>{:else}
    <div class="eje-caja" style:height="{alto}rem">
      <div class="ejes" aria-hidden="true">{#each [1, 0.5, 0] as f (f)}<span style:top="{(1 - f) * 100}%">{num(fondo + t * f, t < 10 ? 1 : 0)}{f === 1 ? ` ${u}` : ''}</span>{/each}</div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
      <div class="plano" role="img" aria-label={resumen} tabindex="0" onpointermove={mueve} onpointerdown={mueve} onpointerleave={() => (i = null)} onkeydown={tecla} onblur={() => (i = null)}>
        <svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
          {#each [0, 50, 100] as y (y)}<line x1="0" x2="1000" y1={y} y2={y} class="guia" />{/each}
          {#each guias as g (g)}<line x1="0" x2="1000" y1={alto100(g)} y2={alto100(g)} class="guia umbral" />{/each}
        </svg>
        <div class="traza" data-traza><svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
          {#if banda && datos.length === 1}<path d={curvas[0]!.banda} class="banda" />{/if}
          {#each curvas as c, k (k)}<path d={c.linea} class="linea s{k}" />{/each}
        </svg></div>
        {#each ultimos as u, k (k)}{#if u}<div class="pto fin s{k}" style:left="{u.x * 100}%" style:top="{alto100(u.v)}%"></div>{/if}{/each}
        {#if i !== null && base[i]}
          <div class="cruz" style:left="{frac * 100}%"></div>
          {#each datos as d, k (d.nombre)}{@const p = en(k, base[i]!.ms)}{#if p && p.v !== null}<div class="pto s{k}" style:left="{frac * 100}%" style:top="{alto100(p.v)}%"></div>{/if}{/each}
          <div class="globo" class:izq={frac > 0.6} style:left="{frac * 100}%">
            <b>{momento(base[i]!.t)}</b>
            {#each datos as d, k (d.nombre)}{@const p = en(k, base[i]!.ms)}<span class="leyenda s{k}">{#if datos.length > 1}<i></i>{d.nombre}{/if} <span class="nums">{p?.v == null ? di('comun.sinDato') : `${num(p.v, decimales)} ${d.u}`}</span></span>{/each}
          </div>
        {/if}
      </div>
      <div class="tiempos" aria-hidden="true">{#each marcas as m (m.f)}<span style:left="{m.f * 100}%" class:pri={m.f === 0} class:ult={m.f === 1}>{momento(m.t)}</span>{/each}</div>
    </div>
  {/if}
</figure>

<style>
  figure { margin: 0; container-type: inline-size; }
  @container (max-width: 36rem) { .tiempos span:nth-child(even) { display: none; } }
  figcaption { display: flex; flex-wrap: wrap; gap: 0.3rem 1.4rem; margin-bottom: 1.7rem; font-size: 0.85rem; color: var(--t2); }
  .leyenda { display: inline-flex; align-items: center; gap: 0.5rem; } .leyenda i { width: 1rem; height: 2px; background: var(--metal); } .leyenda.s1 i { background: #8fa3b8; } .leyenda.s2 i { background: #b5654a; } .leyenda.s3 i { background: #5f9e8f; }
  .eje-caja { position: relative; margin: 1.7rem 0 2rem 3.4rem; }
  .ejes span { position: absolute; right: calc(100% + 0.7rem); translate: 0 -50%; font-size: 0.75rem; color: var(--t3); white-space: nowrap; font-variant-numeric: tabular-nums; }
  .ejes span:first-child { right: auto; left: -3.4rem; translate: 0 -135%; }
  .plano { position: relative; height: 100%; touch-action: pan-y; cursor: crosshair; }
  svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
  .traza { position: absolute; inset: -4px 0; overflow: hidden; } .traza svg { inset: 4px 0; height: calc(100% - 8px); } .fin { width: 6px; height: 6px; margin: -3px; pointer-events: none; }
  .guia { stroke: var(--filo); vector-effect: non-scaling-stroke; }
  .linea { fill: none; stroke: var(--metal); stroke-width: 2; stroke-linejoin: round; vector-effect: non-scaling-stroke; } .linea.s1 { stroke: #8fa3b8; } .linea.s2 { stroke: #b5654a; stroke-dasharray: 7 3; } .linea.s3 { stroke: #5f9e8f; stroke-dasharray: 2 3; } .umbral { stroke: var(--filo-fuerte); stroke-dasharray: 4 4; }
  .banda { fill: var(--metal); opacity: 0.1; }
  .cruz { position: absolute; top: 0; bottom: 0; width: 1px; background: var(--t3); }
  .pto { position: absolute; width: 10px; height: 10px; margin: -5px; border-radius: 50%; background: var(--luz); box-shadow: 0 0 0 2px var(--fondo); } .pto.s1 { background: #8fa3b8; } .pto.s2 { background: #b5654a; } .pto.s3 { background: #5f9e8f; }
  .globo { position: absolute; z-index: 2; bottom: calc(100% - 2.2rem); margin-left: 0.8rem; display: grid; gap: 0.15rem; padding: 0.55rem 0.8rem; border: 1px solid var(--filo-fuerte); background: var(--fondo-2); font-size: 0.82rem; white-space: nowrap; pointer-events: none; }
  .globo.izq { translate: -100% 0; margin-left: -0.8rem; } .globo b { font-weight: 500; color: var(--t2); }
  .tiempos span { position: absolute; top: calc(100% + 0.55rem); translate: -50% 0; font-size: 0.75rem; color: var(--t3); white-space: nowrap; }
  .tiempos .pri { translate: 0 0; } .tiempos .ult { translate: -100% 0; }
  @media (max-width: 700px) { .tiempos span:nth-child(even) { display: none; } }
</style>
