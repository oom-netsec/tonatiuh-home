<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
    // La casa en volumen, sin WebGL: tres láminas SVG calculadas al compilar y apiladas. La cámara es un transform.
  import type { E } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { casa, CAJA, SEP, camino, fraccion, ladoMarca, separar, subida, type Sitio } from './iso';
  import { letreros } from './letreros';
  import Icono from '#lib/componentes/Icono.svelte';
  import Marcador from './Marcador.svelte';
  import Particulas from './Particulas.svelte';

  type Estado = E['Equipo']['estado'];
  let { equipos, enlaces = [], trafico = [], estadoDe, piso = $bindable(null), elegido = $bindable(null), sinMandos = false }:
    { equipos: E['Equipo'][]; enlaces?: E['Enlace'][]; trafico?: E['Resumen']['trafico']; estadoDe: (e: E['Equipo']) => Estado; piso?: string | null; elegido?: string | null; sinMandos?: boolean } = $props();

  const puestos = $derived(equipos.filter((e) => e.lugar && e.etapa !== 'retirado'));
  const sitio = $derived(new Map<string, Sitio>(puestos.map((e) => [e.id, e.lugar as Sitio])));
  const rutas = $derived(enlaces.flatMap((l) => {
    const a = sitio.get(l.a.equipo), b = sitio.get(l.b.equipo);
    if (!a || !b) return [];
    const t = trafico.find((x) => x.enlace === l.id);
    return [{ id: l.id, a: l.a.equipo, b: l.b.equipo, tipo: l.tipo, camino: camino(a, b, l.tipo), entra: t?.entradaBps ?? 0, sale: t?.salidaBps ?? 0 }];
  }));
  const VB = `${CAJA.x} ${CAJA.y} ${CAJA.ancho} ${CAJA.alto}`;
  const punto = (q: [number, number]) => `${(q[0] * CAJA.ancho + CAJA.x).toFixed(1)} ${(q[1] * CAJA.alto + CAJA.y).toFixed(1)}`;
  const trazo = (c: [number, number][]) => c.map((q, i) => `${i ? 'L' : 'M'}${punto(q)}`).join('');

  // La cámara vuela al piso: centra su lámina y la acerca.
  const ZOOM = 1.62;
  const camara = $derived.by(() => {
    if (!piso) return 'none';
    const [cx, cy] = fraccion(piso, casa.ancho / 2, casa.fondo / 2, 0);
    return `translate(${((0.5 - cx) * 100 * ZOOM).toFixed(2)}%, ${((0.5 - cy) * 100 * ZOOM).toFixed(2)}%) scale(${ZOOM})`;
  });
  function volar(id: string | null) { piso = id; elegido = null; nivel.animando(950); }
  function elegir(e: E['Equipo']) { elegido = elegido === e.id ? null : e.id; }

  // Profundidad: cada lámina se recorre distinto cuando el puntero se mueve. Solo con ratón y sin ciclo propio.
  let caja = $state<HTMLElement>();
  function mueve(ev: PointerEvent) {
    if (ev.pointerType !== 'mouse' || !caja || piso || nivel.sinMovimiento) return;
    const r = caja.getBoundingClientRect();
    const x = (ev.clientX - r.left) / r.width - 0.5, y = (ev.clientY - r.top) / r.height - 0.5;
    caja.querySelectorAll<HTMLElement>('.lamina').forEach((l, i) => { l.style.transform = `translate(${(-x * (i - 1) * 9).toFixed(1)}px, ${(-y * (i - 1) * 6).toFixed(1)}px)`; });
  }
  function suelta() { caja?.querySelectorAll<HTMLElement>('.lamina').forEach((l) => { l.style.transform = ''; }); }
  $effect(() => { if (piso) suelta(); });
  // Letreros que caben sin encimarse (al acercarse a un piso): primero los que piden atención.
  let ancho = $state(0), alto = $state(0);
  const lugares = $derived.by(() => {
    const q = puestos.map((e) => fraccion(e.lugar!.piso, e.lugar!.x, e.lugar!.y));
    return piso || !ancho ? q : separar(q.map(([x, y]) => [x * ancho, y * alto]), ladoMarca()).map(([x, y]): [number, number] => [x / ancho, y / alto]);
  });
  // Primero lo que pide atención; en toda la casa, solo eso.
  const PESO = { caido: 0, aviso: 1, desconocido: 3, ok: 4 } as const;
  const conLetrero = $derived.by(() => {
    if (!ancho) return new Map<string, [number, number]>();
    const z = piso ? ZOOM : 1, rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const marcas = puestos.flatMap((e, k) => {
      const s = estadoDe(e), [x, y] = lugares[k]!;
      return piso && e.lugar!.piso !== piso ? [] : [{ id: e.id, x: x * ancho * z, y: y * alto * z, texto: e.nombre, icono: s === 'caido' || s === 'aviso', peso: piso || PESO[s] < 2 ? PESO[s] : 9 }];
    });
    const sx = piso ? ancho : ((caja?.clientWidth ?? ancho) - ancho) / 2, botones = piso || sinMandos ? [] : casa.pisos.map((p): [number, number, number, number] => { const y = ((430 + subida(p.id) - CAJA.y) / CAJA.alto) * alto; return [ancho - rem * 8, y, ancho, y + rem * 2.8]; });
    return letreros(marcas, { radio: piso ? 17 : 11, rem, dentro: piso ? [-1e6, -1e6, 1e6, 1e6] : [-sx, -20, ancho + sx, alto + 20], ocupado: botones });
  });
  const porPiso = (id: string) => puestos.filter((e) => e.lugar!.piso === id);
  const mal = (id: string) => porPiso(id).filter((e) => ['caido', 'aviso'].includes(estadoDe(e))).length;
</script>

{#if !casa.pisos.length}
<!-- 0.2: sin plano, se dice cómo poner uno. -->
<div class="sin-plano"><p>{di('casa.sinPlano')}</p>{#if sesion.puede('importarPisos')}<a class="boton" href="/ajustes/plano">{di('casa.ponerPlano')}</a>{:else}<p class="tenue">{di('casa.sinPlanoPide')}</p>{/if}</div>
{:else}
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="casa" class:cerca={piso} bind:this={caja} onpointermove={mueve} onpointerleave={suelta}>
  <div class="camara" style:--razon={CAJA.ancho / CAJA.alto} style:transform={camara} bind:clientWidth={ancho} bind:clientHeight={alto}>
    {#each casa.pisos as p, i (p.id)}
      <div class="lamina" class:lejos={piso && piso !== p.id} class:abierta={piso === p.id}>
        <svg viewBox={VB} aria-hidden="true" class="nace" style:animation-delay="{i * 70}ms">
          {#if i === 0}<defs>
            <linearGradient id="g-losa" x1="1" y1="0" x2="0" y2="1"><stop offset="0" class="l0" /><stop offset="0.55" class="l1" /><stop offset="1" class="l2" /></linearGradient>
            <linearGradient id="g-muro-h" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="h0" /><stop offset="1" class="h1" /></linearGradient>
            <linearGradient id="g-muro-v" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="v0" /><stop offset="1" class="v1" /></linearGradient>
            <linearGradient id="g-filo" x1="0" y1="1" x2="1" y2="0"><stop offset="0" class="f2" /><stop offset="0.3" class="f1" /><stop offset="0.52" class="f0" /><stop offset="0.8" class="f1" /><stop offset="1" class="f2" /></linearGradient>
          </defs>{/if}
          <g transform="translate(0 {-i * SEP})">
            <path class="sombra" d={p.sombra} />
            {#each p.canto as c (c)}<path class="canto" d={c} />{/each}
            <path class="losa" d={p.losa} />
            {#each p.cuartos as c, ci (ci)}<path class="cuarto" class:abierto={c.abierto} d={c.d} />{/each}
            {#each p.escalones as e, k (k)}<path class="escalon" d={e} />{/each}
            <path class="contorno" d={p.contorno} />
            {#each p.muros as m, k (k)}<path class="muro {m.cara}" class:ext={m.ext} d={m.d} /><path class="arista" class:ext={m.ext} d={m.filo} />{/each}
            {#each p.vigas as v, k (k)}<path class="viga" d={v} />{/each}
            <path class="filo-losa" d={p.filo} />
            {#if piso === p.id}{#each p.cuartos as c, ci (ci)}<text class="nombre" x={c.cx} y={c.cy}>{c.nombre}</text>{/each}{/if}
          </g>
        </svg>
      </div>
    {/each}

    <svg class="cables" viewBox={VB} aria-hidden="true">
      {#each rutas as r (r.id)}
        {#if r.tipo === 'cable' || (elegido && (r.a === elegido || r.b === elegido))}
          <path d={trazo(r.camino)} class="cable" class:wifi={r.tipo === 'wifi'} class:viva={elegido && (r.a === elegido || r.b === elegido)} />
        {/if}
      {/each}
    </svg>

    <Particulas {rutas} quietas={!!piso} />

    {#each puestos as e, k (e.id)}
      {@const [x, y] = lugares[k]!}
      {@const s = estadoDe(e)}
      {@const suyo = !piso || piso === e.lugar!.piso}
      <div class="sitio" class:fuera={!suyo} style:left="{(x * 100).toFixed(3)}%" style:top="{(y * 100).toFixed(3)}%">
        <div class="contra" style:transform="scale({piso ? (1 / ZOOM).toFixed(3) : 1})">
          <Marcador {e} {s} cerca={!!piso} elegido={elegido === e.id} lado={conLetrero.get(e.id)} tab={suyo && !sinMandos} alTocar={() => elegir(e)} />
        </div>
      </div>
    {/each}

    {#if !sinMandos}
      {#each casa.pisos as p (p.id)}
        {#if !piso}
          <button class="piso" style:top="{(((430 + subida(p.id) - CAJA.y) / CAJA.alto) * 100).toFixed(2)}%" onclick={() => volar(p.id)}>
            <b>{p.titulo}</b><span>{di('casa.equipos2', { n: porPiso(p.id).length })}{mal(p.id) ? di('casa.ver', { id: mal(p.id) }) : ''}</span>
          </button>
        {/if}
      {/each}
    {/if}
  </div>
  {#if piso && !sinMandos}
    <div class="mandos">
      {#each casa.pisos as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => volar(p.id)}>{p.titulo}</button>{/each}
      <button class="boton chico" onclick={() => volar(null)}><Icono n="encuadrar" t={16} /> {di('casa.todaCasa')}</button>
    </div>
  {/if}
</div>
{/if}

<style>
  .sin-plano { display: grid; place-content: center; justify-items: center; gap: 1rem; min-height: 16rem; height: 100%; text-align: center; padding: 2rem; } .sin-plano p { max-width: 26rem; margin: 0; }
  .casa { position: relative; width: 100%; height: 100%; container-type: size; display: grid; place-items: center; }
  /* la caja de la maqueta: CAJA en iso.ts */
  .camara { position: relative; aspect-ratio: var(--razon); width: min(100cqw, calc(100cqh * var(--razon))); transition: transform 900ms var(--peso); }
  .lamina { position: absolute; inset: 0; pointer-events: none; transition: transform 620ms var(--peso), opacity 620ms var(--peso); }
  .lejos { opacity: 0.06; }
  svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
  .nace { animation: posa 540ms var(--peso) backwards; }
  @keyframes posa { from { opacity: 0; transform: translateY(-5%); } }

  .l0 { stop-color: #222126; } .l1 { stop-color: #17161a; } .l2 { stop-color: #0e0e11; }
  .h0 { stop-color: #37343a; stop-opacity: 0.94; } .h1 { stop-color: #17161a; stop-opacity: 0.9; }
  .v0 { stop-color: #232227; stop-opacity: 0.94; } .v1 { stop-color: #0f0f12; stop-opacity: 0.92; }
  .f0 { stop-color: var(--luz); } .f1 { stop-color: var(--metal); } .f2 { stop-color: var(--brasa); }
  .sombra { fill: #000; opacity: 0.5; }
  .losa { fill: url(#g-losa); }
  .canto { fill: #050506; }
  .cuarto { fill: none; stroke: #2a282c; stroke-width: 1.2; }
  .cuarto.abierto { fill: rgb(255 244 207 / 0.022); }
  .contorno { fill: none; stroke: var(--brasa); stroke-width: 1.6; opacity: 0.8; }
  .muro.h { fill: url(#g-muro-h); } .muro.v { fill: url(#g-muro-v); }
  .arista { fill: none; stroke: #4b4640; stroke-width: 1.6; }
  .arista.ext { stroke: var(--hondo); stroke-width: 2.2; }
  .escalon { fill: none; stroke: #3f3b38; stroke-width: 2; }
  .viga { fill: none; stroke: var(--brasa); stroke-width: 5; opacity: 0.85; }
  .filo-losa { fill: none; stroke: url(#g-filo); stroke-width: 4; }
  .nombre { fill: var(--t2); font: 400 19px var(--texto-f); text-anchor: middle; }
  .cable { fill: none; stroke: var(--hondo); stroke-width: 2; opacity: 0.3; }
  .cable.viva { stroke: var(--luz); opacity: 0.95; stroke-width: 3; }
  .cable.wifi { stroke-dasharray: 4 9; }
  .cerca .cables { opacity: 0.35; } .cables { pointer-events: none; transition: opacity 620ms var(--peso); }

  .sitio { position: absolute; width: 0; height: 0; transition: opacity 500ms var(--peso); }
  .sitio.fuera { opacity: 0; pointer-events: none; visibility: hidden; }
  .contra { transition: transform 900ms var(--peso); }
  .piso { position: absolute; right: 0; display: grid; justify-items: end; line-height: 1.3; padding: 0.2rem 0 0.2rem 0.5rem; border: 0; background: none; cursor: pointer; text-align: right; white-space: nowrap; }
  .piso b { font: 400 1.02rem var(--titulos); color: var(--t1); } .piso span { font-size: 0.78rem; color: var(--t2); }
  .piso:hover b { color: var(--luz); }
  .mandos { position: absolute; left: 50%; bottom: 0; translate: -50% 0; display: flex; justify-content: center; gap: 0.5rem; padding: 0.5rem; background: #08080a; }
  @container (max-width: 560px) { .piso span { display: none; } .piso b { font-size: 0.84rem; }  .mandos { flex-wrap: wrap; width: 100%; } }
</style>
