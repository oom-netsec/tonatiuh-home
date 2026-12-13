<script lang="ts">
  // Side by side, numbered, with differences marked within the line, a diff map, jumps, search and «differences only».
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import Icon from '#lib/components/Icon.svelte';
  import { onDestroy, tick, untrack } from 'svelte';
  import { Finder } from './finder.svelte';
  import { LENGTH } from './search';
  import DiffLine from './DiffLine.svelte';
  import { blocks, lines } from './compare';
  let { d, nameOf, onClose }: { d: E['Comparison']; nameOf: (id: string) => string; onClose: () => void } = $props();
  let only = $state(false), onlyFinds = $state(false), q = $state(''), regex = $state(false), caps = $state(false), en = $state(-1), box = $state<HTMLElement>(), field = $state<HTMLInputElement>(), narrow = $state(false);
  const bs = $derived(blocks(d.rows));
  const total = $derived(d.account.changes + d.account.removes + d.account.adds);
  const current = $derived(en >= 0 ? bs[en] : undefined);
  const searches = untrack(() => new Finder(d.rows));
  onDestroy(() => { searches.release(); going++; looks?.disconnect(); });
  const r = $derived(searches.result);
  const hs = $derived(new Map(r.rows.map((h) => [h.i, h])));
  const filters = $derived(onlyFinds && !!q && !r.error);
  const NOBODY = new Set<number>();
  const rs = $derived(lines(d.rows, only, only || filters ? new Set(hs.keys()) : NOBODY, filters));
  // Thousands of lines go in blocks: only what is visible and its neighbours are painted; the rest keep their height.
  const BLOCK = 100, MANY = 600, LINE = 22;
  const byBlock = $derived(rs.length > MANY ? Array.from({ length: Math.ceil(rs.length / BLOCK) }, (_, k) => rs.slice(k * BLOCK, (k + 1) * BLOCK)) : [rs]);
  let near = $state.raw(new Set([0, 1]));
  const heights: number[] = [];
  $effect.pre(() => { void byBlock; void narrow; heights.length = 0; });
  let looks: IntersectionObserver | undefined;
  function monitors(k: number) {
    return (e: HTMLElement) => {
      looks ??= new IntersectionObserver((l) => {
        const s = new Set(near);
        for (const x of l) { const n = Number((x.target as HTMLElement).dataset.block); if (x.isIntersecting) s.add(n); else { if (s.delete(n)) heights[n] = (x.target as HTMLElement).offsetHeight; } }
        if (s.size !== near.size || [...s].some((n) => !near.has(n))) near = s;
      }, { root: box, rootMargin: '800px 0px' });
      e.dataset.block = String(k);
      looks.observe(e);
      return () => looks?.unobserve(e);
    };
  }
  // Moves line by line: both columns move together. With «only», what remains in view.
  const stops = $derived(rs.flatMap((x) => (x.type === 'row' && hs.has(x.i) ? [x.i] : [])));
  let in2 = $state(-1);
  $effect(() => { const or = { regex, caps }, text = q; untrack(() => searches.search(text, or)); });
  // A new result goes to its first match, unless the person has jumped since (on a busy machine the frame comes late).
  $effect(() => { void r; const n = stops.length; untrack(() => { in2 = n ? 0 : -1; const g = going; if (n) requestAnimationFrame(() => { if (g === going) view(stops[0]!); }); }); });
  const here = $derived(in2 >= 0 ? stops[in2] : undefined);
  // The current match's block is always painted: a late IntersectionObserver report must not drop it while it is on screen.
  const hereBlock = $derived(here === undefined ? -1 : Math.floor(rs.findIndex((x) => x.type === 'row' && x.i === here) / BLOCK));

  let going = 0;
  /** Its block is painted, it jumps there, and recentres: painting the neighbours changes the height. */
  async function view(i: number, n = ++going) {
    const k = Math.floor(rs.findIndex((x) => x.type === 'row' && x.i === i) / BLOCK);
    // The block above too: painted later, when the observer reports (late on a slow phone), it would push the match down.
    const add = byBlock.length > 1 && k >= 0 ? [k, k - 1].filter((x) => x >= 0 && !near.has(x)) : [];
    if (add.length) near = new Set([...near, ...add]);
    await tick();
    // A fresh report for the block above: if it is out of reach it is measured and let go (no leftover painted blocks).
    const above = box?.querySelector<HTMLElement>(`[data-block="${k - 1}"]`);
    if (above && looks && add.includes(k - 1)) { looks.unobserve(above); looks.observe(above); }
    for (let times = byBlock.length > 1 ? 3 : 1; times && n === going; times--) {
      box?.querySelector(`[data-i="${i}"]`)?.scrollIntoView({ block: 'center' });
      if (times > 1) await new Promise((ok) => setTimeout(ok, 60));
    }
  }
  function go(step: number) { if (!bs.length) return; en = en < 0 ? (step > 0 ? 0 : bs.length - 1) : (en + step + bs.length) % bs.length; view(bs[en]!.since); }
  function goFound(step: number) { if (!stops.length) return; in2 = (Math.max(0, in2) + step + stops.length) % stops.length; view(stops[in2]!); }
  function moveByKey(e: KeyboardEvent) {
    if (document.querySelector('dialog[open]')) return;
    const inField = e.target === field;
    if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'f') { e.preventDefault(); field?.focus(); field?.select(); }
    else if (e.key === 'F3' || (e.key === 'Enter' && inField)) { e.preventDefault(); goFound(e.shiftKey ? -1 : 1); }
    else if (e.key === 'Escape' && inField) { e.preventDefault(); if (q) q = ''; else box?.focus(); }
    else if ((e.target as HTMLElement).closest('input, select, dialog') || e.ctrlKey || e.metaKey || e.altKey) return;
    else if (e.key === 'n') go(1);
    else if (e.key === 'p') go(-1);
  }
  const said = $derived.by(() => {
    if (!q) return '';
    if (searches.searching) return tr('operations.searching');
    if (r.error) return r.error === 'takes' ? tr('operations.expressionTakesTooLong') : tr('operations.expressionIsntValid');
    if (!r.rows.length) return tr('operations.noMatches');
    if (filters && only && !stops.length) return tr('operations.matchesButNotAny');
    return `${tr('operations.leftRight', { to: r.a, b: r.b })}${r.cuts ? tr('operations.onlyFirstOnes') : ''}`;
  });
  const online = $derived.by(() => { const f = here === undefined ? undefined : d.rows[here]; return f ? tr('operations.matchLine', { en: in2 + 1, from: stops.length, line: [f.na, f.nb].filter((x) => x != null).filter((x, k, l) => l.indexOf(x) === k).join(' / ') }) : ''; });
</script>

<svelte:window onkeydown={moveByKey} />
<section class="comp arrives" aria-label={tr('operations.comparison')}>
  <div class="up">
    <button class="button small" onclick={onClose}><Icon n="behind" t={16} /> {tr('operations.backups')}</button>
    <p class="account">{#if total}<b class="change">{tr('operations.changed', { n: d.account.changes })}</b><b class="remove">{tr('operations.removed', { n: d.account.removes })}</b><b class="add">{tr('operations.added', { n: d.account.adds })}</b>{:else}<b class="t-ok">{tr('operations.theyReIdentical')}</b>{/if}</p>
    <div class="row controls">
      <button class="button small" aria-pressed={only} onclick={() => { only = !only; en = -1; }}>{tr('operations.differencesOnly')}</button>
      <button class="button small icon" disabled={!bs.length} aria-label={tr('operations.previousDifferenceP')} title={tr('operations.previousP')} onclick={() => go(-1)}><Icon n="chevronUp" t={18} /></button>
      <span class="nums dim pos">{bs.length ? tr('operations.in', { en: en + 1 || '·', from: bs.length }) : '0'}</span>
      <button class="button small icon" disabled={!bs.length} aria-label={tr('operations.nextDifferenceN')} title={tr('operations.nextN')} onclick={() => go(1)}><Icon n="chevronDown" t={18} /></button>
    </div>
  </div>
  <div class="searches" role="search">
    <label class="finder" class:badStreams={!!r.error && !!q}><span class="viewer-only">{tr('operations.searchBoth')}</span><Icon n="search" t={16} /><input class="field" bind:this={field} bind:value={q} maxlength={LENGTH} placeholder={tr('operations.searchLines')} aria-invalid={!!r.error && !!q} aria-describedby="dicho-busca" autocomplete="off" autocapitalize="none" spellcheck="false" enterkeyhint="search" /></label>
    <div class="row modes">
      <button class="button small" aria-pressed={caps} title={tr('operations.matchCase')} aria-label={tr('operations.matchCase')} onclick={() => (caps = !caps)}>Aa</button>
      <button class="button small mono" aria-pressed={regex} title={tr('operations.regularExpression')} aria-label={tr('operations.regularExpression')} onclick={() => (regex = !regex)}>.*</button>
      <button class="button small" aria-pressed={onlyFinds} onclick={() => (onlyFinds = !onlyFinds)}>{tr('operations.matchesOnly')}</button>
      <button class="button small icon" disabled={!stops.length} aria-label={tr('operations.previousMatchShiftEnter')} title={tr('operations.previousMatchShiftEnter')} onclick={() => goFound(-1)}><Icon n="chevronUp" t={18} /></button>
      <button class="button small icon" disabled={!stops.length} aria-label={tr('operations.nextMatchEnter')} title={tr('operations.nextMatchEnter')} onclick={() => goFound(1)}><Icon n="chevronDown" t={18} /></button>
    </div>
    <p class="said" id="dicho-busca" role="status"><span class:warning-t={!!r.error && !!q}>{said}</span>{#if online}<span class="dim">&nbsp;{online}</span>{/if}</p>
  </div>
  <div class="frame-c" bind:clientWidth={null, (w: number) => { narrow = w < 760; }}>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="lines" class:narrow bind:this={box} tabindex="0" role="region" aria-label={tr('operations.against', { to: nameOf(d.a), b: nameOf(d.b) })}>
      <div class="sides"><b>{nameOf(d.a)}</b><b>{nameOf(d.b)}</b></div>
      {#each byBlock as xs, k (k)}<div {@attach monitors(k)} style:height={near.has(k) || k === hereBlock || byBlock.length === 1 ? undefined : `${heights[k] ?? xs.length * LINE}px`}>{#if near.has(k) || k === hereBlock || byBlock.length === 1}
      {#each xs as x (`${x.type}${x.i}`)}
        {#if x.type === 'gap'}<button class="gap" onclick={() => { only = onlyFinds = false; }}>{x.equal ? tr('operations.identicalLines', { n: x.n }) : tr('operations.moreLines', { n: x.n })}</button>
        {:else}<DiffLine f={x.f} i={x.i} found={hs.get(x.i)} {narrow} here={x.i === here} current={!!current && x.i >= current.since && x.i <= current.until} />
        {/if}
      {/each}
      {/if}</div>{/each}
    </div>
    {#if !only && d.rows.length}
      <div class="map" aria-hidden="true">{#each bs as b, k (k)}<button tabindex="-1" title={tr('operations.goDifference', { k: k + 1 })} class={b.t} class:here={k === en} style:top="{(b.since / d.rows.length) * 100}%" style:height="max(3px, {((b.until - b.since + 1) / d.rows.length) * 100}%)" onclick={() => { en = k; view(b.since); }}></button>{/each}</div>
    {/if}
  </div>
</section>

<style>
  .up { display: flex; flex-wrap: wrap; align-items: center; gap: 0.8rem 1.6rem; margin-bottom: 1rem; } .account { display: flex; gap: 1.3rem; margin: 0; flex: 1; } .account b { font-weight: 500; }
  .account .change { color: var(--warning); } .account .remove { color: var(--down); } .account .add { color: var(--ok); } .pos { min-width: 4.5rem; text-align: center; font-size: 0.85rem; }
  .searches { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 0.9rem; margin-bottom: 0.9rem; } .finder { position: relative; display: flex; align-items: center; } .finder :global(svg) { position: absolute; left: 0.8rem; color: var(--t3); } .finder .field { width: 17rem; min-height: 2.25rem; padding-left: 2.3rem; font: 400 0.88rem var(--mono); } .badStreams .field { border-color: var(--warning); } .modes { gap: 0.4rem; } .said { margin: 0; min-height: 1.4em; font-size: 0.85rem; }
  .frame-c { position: relative; border: 1px solid var(--edge-strong); background: #0a0a0c; }
  .lines { height: max(26rem, calc(100dvh - 24rem)); overflow: auto; padding-right: 14px; font: 400 0.82rem/1.65 var(--mono); outline-offset: -2px; }
  .sides { position: sticky; top: 0; z-index: 2; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); column-gap: 1.6rem; background: #111014; border-bottom: 1px solid var(--edge-strong); font: 500 0.88rem var(--text-font); } .sides b { padding: 0.7rem 0 0.7rem 4rem; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .gap { display: block; width: 100%; min-height: 2rem; padding: 0; border: 0; border-block: 1px solid var(--edge); background: #0d0d10; color: var(--t3); font: 400 0.8rem var(--text-font); cursor: pointer; } .gap:hover { color: var(--t1); }
  .map { position: absolute; top: 2.9rem; bottom: 0; right: 0; width: 12px; border-left: 1px solid var(--edge); background: #0a0a0c; } .map button { position: absolute; left: 1px; right: 1px; padding: 0; border: 0; cursor: pointer; } .map .change { background: var(--warning); } .map .remove { background: var(--down); } .map .add { background: var(--ok); } .map .here { box-shadow: 0 0 0 2px var(--light); }
  /* narrow: one column, the old first and the new below */
  .narrow .sides { grid-template-columns: minmax(0, 1fr); } .narrow .sides b { padding: 0.4rem 1rem; } .narrow .sides b:first-child { color: #ffb3a5; } .narrow .sides b:last-child { color: #b9dcb5; }
  @media (max-width: 700px) { .controls, .searches { width: 100%; } .finder, .finder .field { width: 100%; } .modes { width: 100%; } .said { width: 100%; } .account { flex-basis: 100%; order: 3; flex-wrap: wrap; } .lines { font-size: 0.76rem; } }
</style>
