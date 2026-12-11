<script lang="ts">
  // Text to copy with one tap. The clipboard needs HTTPS and permission: if it can't, the text is left selected.
  import { tr } from '#lib/language/language.svelte';
  import Icon from './Icon.svelte';
  let { text, name = '' }: { text: string; /** what is copied, for the screen reader, if there are several */ name?: string } = $props();
  let box = $state<HTMLElement>(), how = $state<'' | 'yes' | 'hand'>('');
  let t: ReturnType<typeof setTimeout> | undefined;
  $effect(() => { void text; how = ''; return () => clearTimeout(t); });
  async function copy() {
    clearTimeout(t);
    how = '';
    try { await navigator.clipboard.writeText(text); how = 'yes'; t = setTimeout(() => (how = ''), 4000); } catch { if (box) getSelection()?.selectAllChildren(box); how = 'hand'; }
  }
</script>

<div class="copy">
  <pre bind:this={box}>{text}</pre>
  <div class="row"><button type="button" class="button" onclick={copy}><Icon n={how === 'yes' ? 'ok' : 'copy'} t={18} /> {tr('common.copy')}{#if name}<span class="viewer-only"> {name}</span>{/if}</button><p class="note" role="status">{how === 'yes' ? tr('common.copied') : how === 'hand' ? tr('common.selectedPressHoldUse') : ''}</p></div>
</div>

<style>
  .copy { display: grid; gap: 0.7rem; } pre { margin: 0; padding: 0.9rem 1rem; border: 1px solid var(--edge-strong); background: #0a0a0c; font: 400 0.88rem/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: all; -webkit-user-select: all; } .note { margin: 0; min-height: 1.4em; }
</style>
