<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { onMount } from 'svelte';
  import type { E } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { crear, sirve, type Ruta } from './escena';
  import { casa, ladoMarca, separar, type Sitio } from './iso';
  import { letreros } from './letreros';
  import CasaIso from './CasaIso.svelte';
  import Marcador from './Marcador.svelte';

  type Estado = E['Equipo']['estado'];
  let { equipos, enlaces = [], trafico = [], estadoDe, piso = $bindable(null), elegido = $bindable(null), sinMandos = false }:
    { equipos: E['Equipo'][]; enlaces?: E['Enlace'][]; trafico?: E['Resumen']['trafico']; estadoDe: (e: E['Equipo']) => Estado; piso?: string | null; elegido?: string | null; sinMandos?: boolean } = $props();
  let lienzo = $state<HTMLCanvasElement>(), caja = $state<HTMLElement>(), falla = $state(false);
  let s = $state.raw<ReturnType<typeof crear> | null>(null);
  const puestos = $derived(equipos.filter((e) => e.lugar && e.etapa !== 'retirado'));
  const rutas = $derived.by(() => {
    const sitio = new Map(puestos.map((e) => [e.id, e.lugar as Sitio]));
    return enlaces.flatMap((l): Ruta[] => { const a = sitio.get(l.a.equipo), b = sitio.get(l.b.equipo), t = trafico.find((x) => x.enlace === l.id); return a && b ? [{ a, b, cable: l.tipo === 'cable', entra: t?.entradaBps ?? 0, sale: t?.salidaBps ?? 0 }] : []; });
  });
  const marcas = new Map<string, HTMLElement>(), rotulos = new Map<string, HTMLElement>();
  let lados = $state.raw(new Map<string, [number, number]>());
  const PESO = { caido: 0, aviso: 1, desconocido: 3, ok: 4 } as const;
  /** Letreros que no se enciman; se recalcula con cada cuadro y solo se pinta si algo cambió de lado. */
  function acomoda(q: [number, number][]) {
    const marcas = puestos.flatMap((e, k) => { const st = estadoDe(e); return piso && e.lugar!.piso !== piso ? [] : [{ id: e.id, x: q[k]![0], y: q[k]![1], texto: e.nombre, icono: st === 'caido' || st === 'aviso', peso: piso || PESO[st] < 2 ? PESO[st] : 9 }]; });
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize), w = caja!.clientWidth, h = caja!.clientHeight;
    const n = letreros(marcas, { radio: piso ? 17 : 11, rem, dentro: piso ? [-1e6, -1e6, 1e6, 1e6] : [0, -20, w, h + 20], ocupado: sinMandos || piso ? [] : botones });
    if (n.size !== lados.size || [...n].some(([k, v]) => v.join() !== lados.get(k)?.join())) lados = n;
  }
  let botones: [number, number, number, number][] = [];
  const pega = (m: Map<string, HTMLElement>, id: string) => (el: HTMLElement) => { m.set(id, el); s?.tamano(caja!.clientWidth, caja!.clientHeight); return () => { m.delete(id); }; };

  onMount(() => {
    if (!lienzo || !caja) return;
    let x: ReturnType<typeof crear>;
    try {
      x = crear(lienzo, {
        animando: (ms) => nivel.animando(ms),
        perdio: () => { falla = true; nivel.sinTresd(); },
        cuadro: (pr) => {
          const q = puestos.map((e) => pr(e.lugar as Sitio)), q2 = piso ? q : separar(q, ladoMarca());
          puestos.forEach((e, i) => { const el = marcas.get(e.id); if (el) el.style.transform = `translate(${q2[i]![0].toFixed(1)}px, ${q2[i]![1].toFixed(1)}px)`; });
          for (const p of casa.pisos) { const el = rotulos.get(p.id); if (el) { const [a, b] = pr({ piso: p.id, x: casa.ancho, y: 0 }, -150); el.style.transform = `translate(${a.toFixed(1)}px, ${b.toFixed(1)}px)`; } }
          botones = casa.pisos.map((p) => { const [a, b] = pr({ piso: p.id, x: casa.ancho, y: 0 }, -150); return [a - 90, b, a + 40, b + 46]; });
          acomoda(q2);
        },
      });
    } catch { falla = true; nivel.sinTresd(); return; }
    if (nivel.fijo === 'auto' && !sirve(x.render)) { x.soltar(); falla = true; nivel.sinTresd(); return; }
    s = x;
    const o = new ResizeObserver(() => x.tamano(caja!.clientWidth, caja!.clientHeight));
    o.observe(caja);
    const ola = () => { if (!piso) x.ola(rutas); };
    const t = setTimeout(ola, 1300), no = [vivo.al('trafico', ola), vivo.al('resumen', ola)];
    return () => { clearTimeout(t); no.forEach((f) => f()); o.disconnect(); s = null; x.soltar(); };
  });
  $effect(() => { void sesion.datos?.preferencias.tema; if (!s) return; const c = getComputedStyle(document.documentElement), v = (k: string) => c.getPropertyValue(k).trim(); s.colores({ luz: v('--luz'), metal: v('--metal'), hondo: v('--hondo') }); });
  $effect(() => { const p = piso; s?.volar(p); });

  let agarre: { x: number; y: number; id: number } | null = null;
  function baja(e: PointerEvent) { if ((e.target as Element).closest('button') || sinMandos) return; agarre = { x: e.clientX, y: e.clientY, id: e.pointerId }; }
  function mueve(e: PointerEvent) {
    if (!agarre || agarre.id !== e.pointerId) return;
    const dx = e.clientX - agarre.x, dy = e.clientY - agarre.y;
    if (e.pointerType === 'touch' && Math.abs(dy) > Math.abs(dx) * 1.2) { agarre = null; return; } // vertical con el dedo: es desplazar la página
    caja?.setPointerCapture(e.pointerId);
    agarre = { x: e.clientX, y: e.clientY, id: e.pointerId };
    s?.girar(dx, e.pointerType === 'touch' ? 0 : dy);
  }
  const cuantos = (id: string) => puestos.filter((e) => e.lugar!.piso === id).length;
</script>

{#if falla}
  <CasaIso {equipos} {enlaces} {trafico} {estadoDe} {sinMandos} bind:piso bind:elegido />
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="casa" bind:this={caja} onpointerdown={baja} onpointermove={mueve} onpointerup={() => (agarre = null)} onpointercancel={() => (agarre = null)} ondblclick={() => s?.centrar()}>
    <canvas bind:this={lienzo} aria-hidden="true"></canvas>
    {#each puestos as e (e.id)}
      {@const st = estadoDe(e)}
      {@const suyo = !piso || piso === e.lugar!.piso}
      <div class="sitio" class:fuera={!suyo} {@attach pega(marcas, e.id)}><Marcador {e} s={st} cerca={!!piso} elegido={elegido === e.id} lado={lados.get(e.id)} tab={suyo && !sinMandos} alTocar={() => (elegido = elegido === e.id ? null : e.id)} /></div>
    {/each}
    {#if !sinMandos && !piso}
      {#each casa.pisos as p (p.id)}<div class="sitio" {@attach pega(rotulos, p.id)}><button class="piso" onclick={() => { elegido = null; piso = p.id; }}><b>{p.titulo}</b><span>{di('casa.equipos', { id: cuantos(p.id) })}</span></button></div>{/each}
    {/if}
    {#if piso && !sinMandos}
      <div class="mandos">{#each casa.pisos as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => { elegido = null; piso = p.id; }}>{p.titulo}</button>{/each}<button class="boton chico" onclick={() => { elegido = null; piso = null; }}><Icono n="encuadrar" t={16} /> {di('casa.todaCasa')}</button></div>
    {/if}
  </div>
{/if}

<style>
  .casa { position: relative; width: 100%; height: 100%; container-type: size; touch-action: pan-y; cursor: grab; } .casa:active { cursor: grabbing; }
  canvas { position: absolute; top: 0; left: -28%; width: 156%; height: 100%; pointer-events: none; } /* ORILLA en escena.ts */
  .sitio { position: absolute; left: 0; top: 0; width: 0; height: 0; } .fuera { display: none; }
  .piso { position: absolute; right: -2.4rem; top: 0; display: grid; justify-items: end; line-height: 1.3; padding: 0.2rem 0; border: 0; background: none; cursor: pointer; text-align: right; white-space: nowrap; } .piso b { font: 400 1.02rem var(--titulos); } .piso span { font-size: 0.78rem; color: var(--t2); } .piso:hover b { color: var(--luz); }
  .mandos { position: absolute; left: 50%; bottom: 0; translate: -50% 0; display: flex; gap: 0.5rem; padding: 0.5rem; background: #08080a; }
  @container (max-width: 560px) { .piso span { display: none; } .mandos { flex-wrap: wrap; width: 100%; } }
</style>
