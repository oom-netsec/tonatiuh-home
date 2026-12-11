<script lang="ts" generics="T extends Measure">
  // A panel's tiles, in order. While editing: by finger or mouse on their handles, or by keyboard on the handle (arrows, Shift + arrows, Delete).
  import { tick, type Snippet } from 'svelte';
  import { columns, locationIn, measure, move, moveByKey, type Measure } from './grid';
  interface Texts { move: (n: string) => string; measure: (n: string) => string; how: string; says: (n: string, location: number, de: number, width: number, height: number) => string; removed: (n: string) => string }
  let { pieces, editing = false, piece, controls, name, texts, onChange }: { pieces: T[]; editing?: boolean; piece: Snippet<[T]>; /** each tile's other controls while editing */ controls?: Snippet<[T]>; name: (x: T) => string; /** only while editing */ texts?: Texts; onChange?: (l: T[]) => void } = $props();
  const ROW = 144, GAP = 16, BORDER = 70;
  const id = $props.id();
  let box = $state<HTMLElement>(), width = $state(0), said = $state('');
  /** While dragging: the document doesn't move, only the paint order; that way the finger isn't lost. */
  let draft = $state.raw<T[] | null>(null), grab: { id: string; what: 'move' | 'measure'; x: number; y: number; w: number; h: number; pointer: number } | null = null, grabbed = $state('');
  const cols = $derived(columns(width)), view = $derived(draft ?? pieces);
  const order = $derived(new Map(view.map((x, i) => [x.id, { i, x }])));
  const step = () => (width - GAP * (cols - 1)) / cols + GAP;
  const tr = (l: T[], i: string) => { const k = l.findIndex((x) => x.id === i), x = l[k]; if (x) said = texts?.says(name(x), k + 1, l.length, x.width, x.height) ?? ''; };

  function takes(e: PointerEvent, x: T, what: 'move' | 'measure') {
    if (e.button !== 0 || grab) return;
    e.preventDefault();
    (e.currentTarget as HTMLElement).focus();
    grab = { id: x.id, what, x: e.clientX, y: e.clientY, w: x.width, h: x.height, pointer: e.pointerId };
    grabbed = x.id;
    draft = pieces;
  }
  function goes(e: PointerEvent) {
    if (!grab || !box || e.pointerId !== grab.pointer) return;
    if (e.clientY < BORDER) scrollBy(0, -14); else if (e.clientY > innerHeight - BORDER) scrollBy(0, 14);
    const l = draft ?? pieces;
    if (grab.what === 'measure') { draft = measure(l, grab.id, grab.w + Math.round((e.clientX - grab.x) / step()), grab.h + Math.round((e.clientY - grab.y) / (ROW + GAP))); return; }
    const r = box.getBoundingClientRect(), cx = Math.floor((e.clientX - r.left) / step()), cy = Math.floor((e.clientY - r.top) / (ROW + GAP));
    if (cx >= 0 && cx < cols && cy >= 0) draft = move(l, grab.id, locationIn(l, cols, cx, cy));
  }
  function loose(e: PointerEvent) {
    if (!grab || e.pointerId !== grab.pointer) return;
    const l = draft, i = grab.id;
    leave();
    if (l && l !== pieces) { onChange?.(l); tr(l, i); }
  }
  function leave() { grab = null; draft = null; grabbed = ''; }
  async function presses(e: KeyboardEvent, x: T) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'Escape' && grab) { e.preventDefault(); leave(); return; }
    const l = moveByKey(pieces, x.id, e.key, e.shiftKey);
    if (!l) return;
    e.preventDefault();
    if (l === pieces) return tr(l, x.id);
    const k = pieces.findIndex((y) => y.id === x.id), removed = l.length < pieces.length;
    onChange?.(l);
    if (removed) said = texts?.removed(name(x)) ?? ''; else tr(l, x.id);
    await tick(); // moving in the document loses focus: it is given back, or passes to the neighbour
    const f = removed ? l[Math.min(k, l.length - 1)]?.id : x.id;
    if (f) box?.querySelector<HTMLElement>(`[data-piece="${CSS.escape(f)}"] .handle`)?.focus();
  }
  $effect(() => { if (!editing) leave(); });
</script>

<svelte:window onpointermove={goes} onpointerup={loose} onpointercancel={leave} />
{#if editing}<p class="viewer-only" id="{id}-como">{texts?.how}</p>{/if}
<div class="grid" class:editing bind:this={box} bind:clientWidth={width} style:grid-template-columns="repeat({cols}, minmax(0, 1fr))">
  {#each pieces as x (x.id)}
    {@const or = order.get(x.id)}
    {@const m = or?.x ?? x}
    <div class="piece" class:grabbed={grabbed === x.id} data-piece={x.id} style:order={draft ? or?.i : undefined} style:grid-column="span {Math.min(m.width, cols)}" style:grid-row="span {m.height}">
      <div class="inside" inert={editing}>{@render piece(m)}</div>
      {#if editing}
        <button type="button" class="handle" aria-label={texts?.move(name(x))} aria-describedby="{id}-como" onpointerdown={(e) => takes(e, x, 'move')} onkeydown={(e) => presses(e, x)}><i aria-hidden="true"></i></button>
        {#if controls}<div class="controls">{@render controls(m)}</div>{/if}
        <button type="button" class="corner" tabindex="-1" aria-label={texts?.measure(name(x))} onpointerdown={(e) => takes(e, x, 'measure')}><i aria-hidden="true"></i></button>
      {/if}
    </div>
  {/each}
</div>
<p class="viewer-only" role="status">{said}</p>

<style>
  .grid { display: grid; grid-auto-rows: 144px; grid-auto-flow: dense; gap: 16px; }
  .piece { position: relative; min-width: 0; min-height: 0; } .inside { height: 100%; overflow: hidden; } .editing .piece { outline: 1px dashed var(--edge-strong); outline-offset: -1px; } .editing .inside { opacity: 0.55; padding-top: 3.4rem; }
  .piece.grabbed { outline: 2px solid var(--light); z-index: 2; } .grabbed .inside { opacity: 0.9; }
  .controls { position: absolute; right: 0.4rem; top: 0.4rem; display: flex; gap: 0.3rem; } .controls :global(.button) { width: 2.75rem; height: 2.75rem; background: #08080a; }
  .handle, .corner { position: absolute; display: grid; place-items: center; width: 2.75rem; height: 2.75rem; padding: 0; border: 1px solid var(--edge-strong); background: #08080a; color: var(--light); touch-action: none; } .handle { left: 0.4rem; top: 0.4rem; cursor: grab; } .grabbed .handle { cursor: grabbing; } .corner { right: 0.4rem; bottom: 0.4rem; cursor: nwse-resize; }
  .handle i { width: 1.1rem; height: 0.7rem; background: repeating-linear-gradient(currentColor 0 2px, transparent 2px 5px); } .corner i { width: 0.8rem; height: 0.8rem; border: solid currentColor; border-width: 0 2px 2px 0; }
</style>
