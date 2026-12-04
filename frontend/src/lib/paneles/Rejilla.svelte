<script lang="ts" generics="T extends Medida">
  // Las piezas de un panel, en orden. Editando: con dedo o ratón por sus asas, o con el teclado en el asa (flechas, Mayús + flechas, Supr).
  import { tick, type Snippet } from 'svelte';
  import { columnas, lugarEn, medir, mover, tecla, type Medida } from './rejilla';
  interface Textos { mover: (n: string) => string; medir: (n: string) => string; como: string; dice: (n: string, lugar: number, de: number, ancho: number, alto: number) => string; quitada: (n: string) => string }
  let { piezas, editando = false, pieza, mandos, nombre, textos, alCambiar }: { piezas: T[]; editando?: boolean; pieza: Snippet<[T]>; /** otros mandos de cada pieza al editar */ mandos?: Snippet<[T]>; nombre: (x: T) => string; /** solo al editar */ textos?: Textos; alCambiar?: (l: T[]) => void } = $props();
  const FILA = 144, HUECO = 16, BORDE = 70;
  const id = $props.id();
  let caja = $state<HTMLElement>(), ancho = $state(0), dicho = $state('');
  /** Mientras se arrastra: no se mueve el documento, solo el orden en que se pinta; así no se pierde el dedo. */
  let borrador = $state.raw<T[] | null>(null), agarre: { id: string; que: 'mover' | 'medir'; x: number; y: number; w: number; h: number; puntero: number } | null = null, agarrada = $state('');
  const cols = $derived(columnas(ancho)), vista = $derived(borrador ?? piezas);
  const orden = $derived(new Map(vista.map((x, i) => [x.id, { i, x }])));
  const paso = () => (ancho - HUECO * (cols - 1)) / cols + HUECO;
  const di = (l: T[], i: string) => { const k = l.findIndex((x) => x.id === i), x = l[k]; if (x) dicho = textos?.dice(nombre(x), k + 1, l.length, x.ancho, x.alto) ?? ''; };

  function toma(e: PointerEvent, x: T, que: 'mover' | 'medir') {
    if (e.button !== 0 || agarre) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).focus();
    agarre = { id: x.id, que, x: e.clientX, y: e.clientY, w: x.ancho, h: x.alto, puntero: e.pointerId };
    agarrada = x.id;
    borrador = piezas;
  }
  function va(e: PointerEvent) {
    if (!agarre || !caja || e.pointerId !== agarre.puntero) return;
    if (e.clientY < BORDE) scrollBy(0, -14); else if (e.clientY > innerHeight - BORDE) scrollBy(0, 14);
    const l = borrador ?? piezas;
    if (agarre.que === 'medir') { borrador = medir(l, agarre.id, agarre.w + Math.round((e.clientX - agarre.x) / paso()), agarre.h + Math.round((e.clientY - agarre.y) / (FILA + HUECO))); return; }
    const r = caja.getBoundingClientRect(), cx = Math.floor((e.clientX - r.left) / paso()), cy = Math.floor((e.clientY - r.top) / (FILA + HUECO));
    if (cx >= 0 && cx < cols && cy >= 0) borrador = mover(l, agarre.id, lugarEn(l, cols, cx, cy));
  }
  function suelta(e: PointerEvent) {
    if (!agarre || e.pointerId !== agarre.puntero) return;
    const l = borrador, i = agarre.id;
    deja();
    if (l && l !== piezas) { alCambiar?.(l); di(l, i); }
  }
  function deja() { agarre = null; borrador = null; agarrada = ''; }
  async function pulsa(e: KeyboardEvent, x: T) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'Escape' && agarre) { e.preventDefault(); deja(); return; }
    const l = tecla(piezas, x.id, e.key, e.shiftKey);
    if (!l) return;
    e.preventDefault();
    if (l === piezas) return di(l, x.id);
    const k = piezas.findIndex((y) => y.id === x.id), quitada = l.length < piezas.length;
    alCambiar?.(l);
    if (quitada) dicho = textos?.quitada(nombre(x)) ?? ''; else di(l, x.id);
    await tick(); // al moverse en el documento pierde el foco: se le devuelve, o pasa a la de junto
    const f = quitada ? l[Math.min(k, l.length - 1)]?.id : x.id;
    if (f) caja?.querySelector<HTMLElement>(`[data-pieza="${CSS.escape(f)}"] .asa`)?.focus();
  }
  $effect(() => { if (!editando) deja(); });
</script>

<svelte:window onpointermove={va} onpointerup={suelta} onpointercancel={deja} />
{#if editando}<p class="solo-lector" id="{id}-como">{textos?.como}</p>{/if}
<div class="rejilla" class:editando bind:this={caja} bind:clientWidth={ancho} style:grid-template-columns="repeat({cols}, minmax(0, 1fr))">
  {#each piezas as x (x.id)}
    {@const o = orden.get(x.id)}
    {@const m = o?.x ?? x}
    <div class="pieza" class:agarrada={agarrada === x.id} data-pieza={x.id} style:order={borrador ? o?.i : undefined} style:grid-column="span {Math.min(m.ancho, cols)}" style:grid-row="span {m.alto}">
      <div class="dentro" inert={editando}>{@render pieza(m)}</div>
      {#if editando}
        <button type="button" class="asa" aria-label={textos?.mover(nombre(x))} aria-describedby="{id}-como" onpointerdown={(e) => toma(e, x, 'mover')} onkeydown={(e) => pulsa(e, x)}><i aria-hidden="true"></i></button>
        {#if mandos}<div class="mandos">{@render mandos(m)}</div>{/if}
        <button type="button" class="esquina" tabindex="-1" aria-label={textos?.medir(nombre(x))} onpointerdown={(e) => toma(e, x, 'medir')}><i aria-hidden="true"></i></button>
      {/if}
    </div>
  {/each}
</div>
<p class="solo-lector" role="status">{dicho}</p>

<style>
  .rejilla { display: grid; grid-auto-rows: 144px; grid-auto-flow: dense; gap: 16px; }
  .pieza { position: relative; min-width: 0; min-height: 0; } .dentro { height: 100%; overflow: hidden; } .editando .pieza { outline: 1px dashed var(--filo-fuerte); outline-offset: -1px; } .editando .dentro { opacity: 0.55; padding-top: 3.4rem; }
  .pieza.agarrada { outline: 2px solid var(--luz); z-index: 2; } .agarrada .dentro { opacity: 0.9; }
  .mandos { position: absolute; right: 0.4rem; top: 0.4rem; display: flex; gap: 0.3rem; } .mandos :global(.boton) { width: 2.75rem; height: 2.75rem; background: #08080a; }
  .asa, .esquina { position: absolute; display: grid; place-items: center; width: 2.75rem; height: 2.75rem; padding: 0; border: 1px solid var(--filo-fuerte); background: #08080a; color: var(--luz); touch-action: none; } .asa { left: 0.4rem; top: 0.4rem; cursor: grab; } .agarrada .asa { cursor: grabbing; } .esquina { right: 0.4rem; bottom: 0.4rem; cursor: nwse-resize; }
  .asa i { width: 1.1rem; height: 0.7rem; background: repeating-linear-gradient(currentColor 0 2px, transparent 2px 5px); } .esquina i { width: 0.8rem; height: 0.8rem; border: solid currentColor; border-width: 0 2px 2px 0; }
</style>
