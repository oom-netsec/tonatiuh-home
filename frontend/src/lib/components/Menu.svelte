<script lang="ts" module>
  /** `not`: why it can't be done now; shown in grey, can be focused and heard, and does nothing. */
  export interface Option { id: string; name: string; note?: string; danger?: boolean; not?: string | null; run: () => void }
</script>

<script lang="ts">
  // A button that opens a list of commands. By keyboard: arrows, Home, End, a letter, Esc; on choosing, focus returns to the button.
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';
  let { name, options }: { name: string; options: Option[] } = $props();
  let open = $state(false), list = $state<HTMLElement>(), box = $state<HTMLElement>(), button = $state<HTMLButtonElement>();
  const id = $props.id();
  const items = () => [...(box?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])];
  async function openMenu(last = false) { open = true; await tick(); list?.scrollIntoView({ block: 'nearest' }); (last ? items().at(-1) : items()[0])?.focus({ preventScroll: !last }); }
  function close(focus = true) { open = false; if (focus) button?.focus(); }
  function moveByKey(e: KeyboardEvent) {
    const l = items(), k = l.indexOf(document.activeElement as HTMLElement);
    const a = (n: number) => { e.preventDefault(); l[(n + l.length) % l.length]?.focus(); };
    if (e.key === 'ArrowDown') a(k + 1);
    else if (e.key === 'ArrowUp') a(k - 1);
    else if (e.key === 'Home') a(0);
    else if (e.key === 'End') a(-1);
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === 'Tab') close(false);
    else if (e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.metaKey) { const n = [...l.slice(k + 1), ...l.slice(0, k + 1)].find((x) => x.textContent?.trim().toLowerCase().startsWith(e.key.toLowerCase())); if (n) { e.preventDefault(); n.focus(); } }
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !box?.contains(e.target as Node)) close(false); }} />

<div class="menu" bind:this={box}>
  <button class="button" bind:this={button} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined}
    onclick={() => (open ? close() : openMenu())} onkeydown={(e) => { if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); void openMenu(e.key === 'ArrowUp'); } }}>{name} <Icon n="chevronDown" t={16} /></button>
  {#if open}
    <div class="list" {id} bind:this={list} role="menu" tabindex="-1" aria-label={name} onkeydown={moveByKey}>
      {#each options as or (or.id)}<button role="menuitem" tabindex="-1" class:danger={or.danger && !or.not} aria-disabled={!!or.not} onclick={() => { if (or.not) return; close(); or.run(); }}><b>{or.name}</b>{#if or.not || or.note}<span>{or.not || or.note}</span>{/if}</button>{/each}
    </div>
  {/if}
</div>

<style>
  .menu { position: relative; }
  .list, .list button { scroll-margin: 4.5rem 0 calc(var(--bottom-height) + 1rem); }
  .list { position: absolute; z-index: 30; left: 0; top: calc(100% + 0.4rem); display: grid; width: min(23rem, calc(100vw - 2 * var(--gutter))); padding: 0.35rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); background: var(--bg-2); box-shadow: 0 20px 60px #000; animation: sube var(--medium) var(--ease); }
  .list::after { content: ''; position: absolute; top: 100%; width: 1px; height: calc(var(--bottom-height) + 1rem); } /* at the bottom of the page, so it doesn't end up under the bar */
  .list button { display: grid; gap: 0.15rem; min-height: 2.75rem; align-content: center; padding: 0.55rem 0.8rem; border: 0; background: none; text-align: left; cursor: pointer; } .list b { font-weight: 500; } .list span { font-size: 0.82rem; color: var(--t2); line-height: 1.35; }
  .list button:hover, .list button:focus-visible { background: var(--veil); outline: 1px solid var(--deep); outline-offset: -1px; } .danger b { color: #ffb3a5; } [aria-disabled='true'] { cursor: not-allowed; } [aria-disabled='true'] b { color: var(--t3); }
  @media (max-width: 620px) { .menu { flex: 1; } .menu > .button { width: 100%; } }
</style>
