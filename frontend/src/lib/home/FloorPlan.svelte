<script lang="ts">
  // Un piso visto desde arriba, completo como el de la casa, con lo que se le ponga encima. Coordenadas: plano.ts.
  import { tr } from '#lib/language/language.svelte';
  import type { Snippet } from 'svelte';
  import { useFloors } from '#lib/state/readings';
  import { num } from '#lib/format';
  import { home } from './iso';
  import type { Home } from './layout';
  import { toFloorPlan, box, roomsOf, stairsOf, names as labels, EDGE, points } from './floorPlan';
  let { floor, children, label, role = 'img', busy = [], small = false }: { floor: string; children?: Snippet; label: string; role?: 'img' | 'group'; busy?: number[][]; small?: boolean } = $props();
  const id = $props.id();
  const p = $derived(home.floors.find((x) => x.id === floor) ?? home.floors[0] ?? { id: '', title: '', entrance: null, wallSegments: [] as Home['floors'][number]['wallSegments'] });
  const r = useFloors();
  const api = $derived(r.data?.find((x) => x.id === p.id));
  const rooms = $derived(roomsOf(p.id, api?.rooms));
  // 0.2: la imagen que subió el usuario, estirada a la medida del piso y debajo de los cuartos dibujados.
  // Sin medidas propias (un plano importado), la del terreno. En la casa el piso empieza en x = 0, y = 0; en la pantalla, la calle (y = fondo) va a la izquierda.
  const width = $derived(api?.widthCm ?? home.width), length = $derived(api?.depthCm ?? home.depth);
  const depth = $derived(api?.background ? `/api/v1/home/floors/${encodeURIComponent(p.id)}/background?v=${encodeURIComponent(api.background.changed)}` : null);
  // Cada cuarto tapa al anterior, como en el plano de la casa: donde dos se traslapan queda un solo muro. Lo punteado va debajo.
  const inOrder = $derived([...rooms].sort((a, b) => Number(b.style === 'punteado') - Number(a.style === 'punteado')));
  /** Vigas a lo ancho, como en la casa; huellas a lo largo de la escalera. */
  const lines = (pol: number[][], step: number) => { const c = box(pol), n = Math.max(1, Math.round((c.y1 - c.y0) / step)); return Array.from({ length: n - 1 }, (_, i) => { const y = c.y0 + ((c.y1 - c.y0) * (i + 1)) / n, [a, b] = toFloorPlan(c.x0, y), [d, e] = toFloorPlan(c.x1, y); return `M${a} ${b}L${d} ${e}`; }).join(''); };
  const stair = $derived(stairsOf(p.id));
  const edge = $derived.by(() => { const e = p.entrance; if (!e) return null; const [x1, y1] = toFloorPlan(e[0]![0]!, e[0]![1]!), [x2, y2] = toFloorPlan(e[1]![0]!, e[1]![1]!); const y = (y1 + y2) / 2, free = [[-44, 0], [-44, -80], [-44, 80], [44, 0]].find(([dx, dy]) => !busy.some((or) => or[0]! < x1 + dx! + 38 && or[2]! > x1 + dx! - 38 && or[1]! < y + dy! + 14 && or[3]! > y + dy! - 14)) ?? [-44, 0]; return { line: { x1, y1, x2, y2 }, x: x1 + free[0]!, y: y + free[1]! + 6 }; });
</script>

<div class="sheet" class:small>
<svg class:with-background={!!depth} viewBox="{-EDGE.x} {-EDGE.y} {home.depth + 2 * EDGE.x} {home.width + 2 * EDGE.y}" role={role} aria-label={label} data-floor={p.id}>
  <defs><pattern id="{id}-rayas" width="16" height="16" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><path class="line-e" d="M0 0V16" /></pattern></defs>
  {#if depth}<image class="depth" href={depth} x={home.depth - length} y="0" width={length} height={width} preserveAspectRatio="none" />{/if}
  {#each inOrder as c, i (i)}
    <polygon class="room {c.style ?? ''}" data-room={c.name} points={points(c.polygon)} />
    {#if c.style === 'pergola'}<path class="pergola-v" d={lines(c.polygon, 44)} />{:else if c.type === 'stairs'}<path class="fingerprint" d={lines(c.polygon, 28)} />{/if}
  {/each}
  {#if stair}<polygon class="stairs" points={points(stair.polygon)} style:fill="url(#{id}-rayas)" />{/if}
  <rect class="outline" x="0" y="0" width={home.depth} height={home.width} />
  {#if edge}<line class="entrance" {...edge.line} />{/if}
  <g class="textos">
    {#each labels(rooms, busy, small) as t, i (i)}
      <text class="name" class:small={t.small} x={t.x} y={t.y} transform={t.vertical ? `rotate(-90 ${t.x} ${t.y})` : undefined}>{t.name}</text>
      {#if t.area}<text class="area" x={t.x} y={t.y + 29}>≈ {num(t.area, 1)} m²</text>{/if}
      {#if t.note}<text class="note" x={t.x} y={t.y + 54}>{t.note}</text>{/if}
    {/each}
    {#if stair}<text class="name small stair" x={stair.x} y={stair.y + 7}>{stair.text}</text>{/if}
    {#if edge}<text class="note light" x={edge.x} y={edge.y}>{tr('home.entrance')}</text>{/if}
    <text class="side" transform="translate(-30 {home.width / 2}) rotate(-90)">{tr('home.street')}</text>
    <text class="side" transform="translate({home.depth + 44} {home.width / 2}) rotate(-90)">{tr('home.back')}</text>
    <text class="side thin" x={home.depth / 2} y={home.width + 34}>{tr('home.wallSharedNeighbors')}</text>
  </g>
  {@render children?.()}
</svg>
</div>

<style>
  svg { display: block; width: 100%; height: auto; overflow: hidden; }
  .room { fill: #16151a; stroke: #85796a; stroke-width: 5; } .with-background .room { fill-opacity: 0.3; } .depth { opacity: 0.85; } .room.punteado { fill: #0b0b0e; stroke-dasharray: 14 10; }
  .room.pergola { fill: color-mix(in srgb, var(--metal) 5%, #0e0e11); } .pergola-v { fill: none; stroke: var(--brasa); stroke-width: 5; opacity: 0.8; }
  .fingerprint { fill: none; stroke: #35322f; stroke-width: 2.5; }
  .stairs { stroke: var(--hondo); stroke-width: 4; stroke-dasharray: 12 8; } .line-e { stroke: var(--hondo); stroke-width: 3; opacity: 0.55; }
  .outline { fill: none; stroke: var(--hondo); stroke-width: 8; stroke-linejoin: miter; } .entrance { stroke: var(--luz); stroke-width: 14; }
  text { text-anchor: middle; pointer-events: none; paint-order: stroke; stroke: #0c0c0f; stroke-width: 5px; stroke-linejoin: round; font: 400 18px var(--texto-f); fill: var(--t2); }
  .name { font: 400 27px var(--titulos); fill: var(--t1); } .name.small { font-size: 20px; } .note { font-size: 17px; fill: var(--t3); } .light, .stair { fill: var(--luz); }
  .side { stroke: none; font: 400 20px var(--titulos); letter-spacing: 0.14em; fill: var(--t2); } .thin { font: 400 17px var(--texto-f); letter-spacing: 0; fill: var(--t3); }
  polygon, rect, path, line { pointer-events: none; }
  /* chica: solo los nombres, más grandes */
  .small .name { font-size: 32px; } .small :is(.side, .light, .stair) { font-size: 27px; } .small .name.small:not(.stair) { font-size: 24px; } .small .thin { font-size: 25px; }
</style>
