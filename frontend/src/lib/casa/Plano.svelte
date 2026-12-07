<script lang="ts">
  // Un piso visto desde arriba, completo como el de la casa, con lo que se le ponga encima. Coordenadas: plano.ts.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { Snippet } from 'svelte';
  import { usarPisos } from '#lib/estado/lecturas';
  import { num } from '#lib/formato';
  import { casa } from './iso';
  import type { Casa } from './maqueta';
  import { aPlano, caja, cuartosDe, escaleraDe, nombres as letreros, ORILLA, puntos } from './plano';
  let { piso, children, etiqueta, rol = 'img', ocupado = [], chica = false }: { piso: string; children?: Snippet; etiqueta: string; rol?: 'img' | 'group'; ocupado?: number[][]; chica?: boolean } = $props();
  const id = $props.id();
  const p = $derived(casa.pisos.find((x) => x.id === piso) ?? casa.pisos[0] ?? { id: '', titulo: '', entrada: null, muros: [] as Casa['pisos'][number]['muros'] });
  const r = usarPisos();
  const delApi = $derived(r.datos?.find((x) => x.id === p.id));
  const cuartos = $derived(cuartosDe(p.id, delApi?.cuartos));
  // 0.2: la imagen que subió el usuario, estirada a la medida del piso y debajo de los cuartos dibujados.
  // Sin medidas propias (un plano importado), la del terreno. En la casa el piso empieza en x = 0, y = 0; en la pantalla, la calle (y = fondo) va a la izquierda.
  const ancho = $derived(delApi?.anchoCm ?? casa.ancho), largo = $derived(delApi?.fondoCm ?? casa.fondo);
  const fondo = $derived(delApi?.fondo ? `/api/v1/casa/pisos/${encodeURIComponent(p.id)}/fondo?v=${encodeURIComponent(delApi.fondo.cambiado)}` : null);
  // Cada cuarto tapa al anterior, como en el plano de la casa: donde dos se traslapan queda un solo muro. Lo punteado va debajo.
  const enOrden = $derived([...cuartos].sort((a, b) => Number(b.estilo === 'punteado') - Number(a.estilo === 'punteado')));
  /** Vigas a lo ancho, como en la casa; huellas a lo largo de la escalera. */
  const rayas = (pol: number[][], paso: number) => { const c = caja(pol), n = Math.max(1, Math.round((c.y1 - c.y0) / paso)); return Array.from({ length: n - 1 }, (_, i) => { const y = c.y0 + ((c.y1 - c.y0) * (i + 1)) / n, [a, b] = aPlano(c.x0, y), [d, e] = aPlano(c.x1, y); return `M${a} ${b}L${d} ${e}`; }).join(''); };
  const esc = $derived(escaleraDe(p.id));
  const puerta = $derived.by(() => { const e = p.entrada; if (!e) return null; const [x1, y1] = aPlano(e[0]![0]!, e[0]![1]!), [x2, y2] = aPlano(e[1]![0]!, e[1]![1]!); const y = (y1 + y2) / 2, libre = [[-44, 0], [-44, -80], [-44, 80], [44, 0]].find(([dx, dy]) => !ocupado.some((o) => o[0]! < x1 + dx! + 38 && o[2]! > x1 + dx! - 38 && o[1]! < y + dy! + 14 && o[3]! > y + dy! - 14)) ?? [-44, 0]; return { linea: { x1, y1, x2, y2 }, x: x1 + libre[0]!, y: y + libre[1]! + 6 }; });
</script>

<div class="hoja" class:chica>
<svg class:con-fondo={!!fondo} viewBox="{-ORILLA.x} {-ORILLA.y} {casa.fondo + 2 * ORILLA.x} {casa.ancho + 2 * ORILLA.y}" role={rol} aria-label={etiqueta} data-piso={p.id}>
  <defs><pattern id="{id}-rayas" width="16" height="16" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><path class="raya-e" d="M0 0V16" /></pattern></defs>
  {#if fondo}<image class="fondo" href={fondo} x={casa.fondo - largo} y="0" width={largo} height={ancho} preserveAspectRatio="none" />{/if}
  {#each enOrden as c, i (i)}
    <polygon class="cuarto {c.estilo ?? ''}" data-cuarto={c.nombre} points={puntos(c.poligono)} />
    {#if c.estilo === 'pergola'}<path class="pergola-v" d={rayas(c.poligono, 44)} />{:else if c.tipo === 'escalera'}<path class="huella" d={rayas(c.poligono, 28)} />{/if}
  {/each}
  {#if esc}<polygon class="escalera" points={puntos(esc.poligono)} style:fill="url(#{id}-rayas)" />{/if}
  <rect class="contorno" x="0" y="0" width={casa.fondo} height={casa.ancho} />
  {#if puerta}<line class="entrada" {...puerta.linea} />{/if}
  <g class="textos">
    {#each letreros(cuartos, ocupado, chica) as t, i (i)}
      <text class="nombre" class:chico={t.chico} x={t.x} y={t.y} transform={t.vertical ? `rotate(-90 ${t.x} ${t.y})` : undefined}>{t.nombre}</text>
      {#if t.area}<text class="area" x={t.x} y={t.y + 29}>≈ {num(t.area, 1)} m²</text>{/if}
      {#if t.nota}<text class="nota" x={t.x} y={t.y + 54}>{t.nota}</text>{/if}
    {/each}
    {#if esc}<text class="nombre chico esc" x={esc.x} y={esc.y + 7}>{esc.texto}</text>{/if}
    {#if puerta}<text class="nota luz" x={puerta.x} y={puerta.y}>{di('casa.entrada')}</text>{/if}
    <text class="lado" transform="translate(-30 {casa.ancho / 2}) rotate(-90)">{di('casa.calle')}</text>
    <text class="lado" transform="translate({casa.fondo + 44} {casa.ancho / 2}) rotate(-90)">{di('casa.fondo')}</text>
    <text class="lado fino" x={casa.fondo / 2} y={casa.ancho + 34}>{di('casa.muroCasaVecina')}</text>
  </g>
  {@render children?.()}
</svg>
</div>

<style>
  svg { display: block; width: 100%; height: auto; overflow: hidden; }
  .cuarto { fill: #16151a; stroke: #85796a; stroke-width: 5; } .con-fondo .cuarto { fill-opacity: 0.3; } .fondo { opacity: 0.85; } .cuarto.punteado { fill: #0b0b0e; stroke-dasharray: 14 10; }
  .cuarto.pergola { fill: color-mix(in srgb, var(--metal) 5%, #0e0e11); } .pergola-v { fill: none; stroke: var(--brasa); stroke-width: 5; opacity: 0.8; }
  .huella { fill: none; stroke: #35322f; stroke-width: 2.5; }
  .escalera { stroke: var(--hondo); stroke-width: 4; stroke-dasharray: 12 8; } .raya-e { stroke: var(--hondo); stroke-width: 3; opacity: 0.55; }
  .contorno { fill: none; stroke: var(--hondo); stroke-width: 8; stroke-linejoin: miter; } .entrada { stroke: var(--luz); stroke-width: 14; }
  text { text-anchor: middle; pointer-events: none; paint-order: stroke; stroke: #0c0c0f; stroke-width: 5px; stroke-linejoin: round; font: 400 18px var(--texto-f); fill: var(--t2); }
  .nombre { font: 400 27px var(--titulos); fill: var(--t1); } .nombre.chico { font-size: 20px; } .nota { font-size: 17px; fill: var(--t3); } .luz, .esc { fill: var(--luz); }
  .lado { stroke: none; font: 400 20px var(--titulos); letter-spacing: 0.14em; fill: var(--t2); } .fino { font: 400 17px var(--texto-f); letter-spacing: 0; fill: var(--t3); }
  polygon, rect, path, line { pointer-events: none; }
  /* chica: solo los nombres, más grandes */
  .chica .nombre { font-size: 32px; } .chica :is(.lado, .luz, .esc) { font-size: 27px; } .chica .nombre.chico:not(.esc) { font-size: 24px; } .chica .fino { font-size: 25px; }
</style>
