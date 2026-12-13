<script lang="ts">
  // One line of a diff, side by side or, when narrow, one above the other. Differences and matches show at once.
  import { tr } from '#lib/language/language.svelte';
  import { chunks, type SearchMatch } from './search';
  import { mark, type Row } from './compare';
  let { f, i, found, narrow = false, here = false, current = false }: { f: Row; i?: number; found?: SearchMatch; narrow?: boolean; here?: boolean; current?: boolean } = $props();
  const NOTHING: [number, number][] = [];
  const m = $derived(f.t === 'change' ? mark(f.a ?? '', f.b ?? '') : null);
  const segment = (x: [string, string, string] | undefined): [number, number] | null => (x && x[1] ? [x[0].length, x[0].length + x[1].length] : null);
  const SIGN = { same: '', change: '≠', remove: '−', add: '+' } as const;
  const SAID = { same: '', change: tr('operations.changed2'), remove: tr('operations.removed2'), add: tr('operations.added2') } as const;
</script>

{#snippet line(text: string | null, diff: [number, number] | null, hh: [number, number][])}{#each chunks(text ?? '', diff, hh) as z, k (k)}{#if z.diff}<mark class:h={z.h}>{z.t}</mark>{:else if z.h}<span class="h">{z.t}</span>{:else}{z.t}{/if}{/each}{/snippet}

<div class="r {f.t}" class:narrow class:here class:current data-i={i}>
  {#if f.t !== 'same'}<span class="viewer-only">{SAID[f.t]}:</span>{/if}
  <span class="n na">{f.na ?? ''}</span><code class="a">{@render line(f.a, segment(m?.[0]), found?.a ?? NOTHING)}</code>
  <span class="s" aria-hidden="true">{SIGN[f.t]}</span>
  <span class="n nb">{f.nb ?? ''}</span><code class="b">{@render line(f.b, segment(m?.[1]), found?.b ?? NOTHING)}</code>
</div>

<style>
  /* no content-visibility: rows laid out late change height after a jump and carry the match out of view (Comparer paints by blocks already) */
  .r { display: grid; grid-template-columns: 3.4rem minmax(0, 1fr) 1.6rem 3.4rem minmax(0, 1fr); }
  code { font: inherit; white-space: pre-wrap; overflow-wrap: anywhere; padding: 0 0.6rem; min-height: 1.65em; } .n { color: var(--t3); text-align: right; padding-right: 0.8rem; user-select: none; } .s { text-align: center; color: var(--t2); user-select: none; }
  .change code { background: #21170d; } .change mark { background: #7a4a1a; color: #fff3e2; } .remove .a { background: #2a1310; color: #ffd0c6; } .add .b { background: #12210f; color: #d3edcf; } .remove .b, .add .a { background: repeating-linear-gradient(135deg, #0f0f11 0 6px, #0b0b0d 6px 12px); }
  .change .s { color: var(--warning); } .remove .s { color: var(--down); } .add .s { color: var(--ok); }
  .current { box-shadow: inset 3px 0 0 var(--metal), inset -3px 0 0 var(--metal); }
  /* matches get an outline, not a background: the diff color still shows underneath */
  .h { box-shadow: inset 0 0 0 1px var(--metal), inset 0 -2px 0 var(--light); color: var(--light); border-radius: 1px; -webkit-box-decoration-break: clone; box-decoration-break: clone; } .here { background: var(--veil); } .here .h { box-shadow: inset 0 0 0 2px var(--light); } .here .n { color: var(--light); }
  .narrow { grid-template-columns: 2.8rem minmax(0, 1fr); } .narrow .s { display: none; } .same.narrow .nb, .same.narrow .b { display: none; }
  .remove.narrow .b, .add.narrow .a, .remove.narrow .nb, .add.narrow .na { display: none; }
  .change.narrow .a { background: #2a1310; } .change.narrow .b { background: #12210f; }
  /* when narrow there is no sign column: it goes next to the number, so it isn't color alone */
  .remove.narrow .na::after, .change.narrow .na::after { content: ' −'; color: var(--down); } .add.narrow .nb::after, .change.narrow .nb::after { content: ' +'; color: var(--ok); }
</style>
