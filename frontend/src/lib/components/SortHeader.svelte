<script lang="ts" generics="T">
  // The header of a sortable column: asc → desc → unsorted, with its arrow; aria-sort only on the sorted one.
  // As cards (phone) the header is hidden: its button leaves the tab order and sorting goes through «Sort by».
  import type { Snippet } from 'svelte';
  import { language } from '#lib/language/language.svelte';
  import type { Order } from './order.svelte';
  import { tiles } from './tiles.svelte';
  let { or, k, class: cssClass = '', children }: { or: Order<T>; k: string; class?: string; children: Snippet } = $props();
  const s = $derived(or.aria(k));
  let caption = $state<HTMLElement>();
  $effect(() => { void language.current; const t = caption?.textContent?.trim(); if (t && or.names[k] !== t) or.names[k] = t; });
</script>

<th class={cssClass} aria-sort={s === 'none' ? undefined : s}><button type="button" class="order" tabindex={tiles.current ? -1 : undefined} onclick={() => or.toggle(k)}><span bind:this={caption}>{@render children()}</span><span class="arrow" class:set={s !== 'none'} aria-hidden="true">{s === 'ascending' ? '▲' : s === 'descending' ? '▼' : '↕'}</span></button></th>

<style>
  .order { all: unset; display: inline-flex; align-items: center; gap: 0.35rem; min-height: 24px; cursor: pointer; color: inherit; font: inherit; text-transform: inherit; letter-spacing: inherit; }
  .order:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  th.right .order { flex-direction: row; justify-content: flex-end; width: 100%; }
  .arrow { font-size: 0.7em; color: var(--t3); } .arrow.set { color: var(--light); }
</style>
