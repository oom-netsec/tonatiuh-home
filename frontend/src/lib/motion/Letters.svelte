<script lang="ts">
  // A title that drops in letter by letter on entry. The screen reader hears the whole title; when done it is plain text again.
  import { onMount, untrack } from 'svelte';
  import { choreography } from './choreography';
  import { level } from '#lib/state/level.svelte';
  import { LEAVE_MS, WEIGHT } from './timings';
  let { text }: { text: string } = $props();
  const born = untrack(() => text);
  let split = $state(choreography.isOpen && !level.noMotion && !choreography.cuts && born.trim().length > 0 && born.length <= 34);
  let box = $state<HTMLElement>();
  const words = born.split(' ');
  // on Base, up to twelve letters; a longer title drops by words (each letter is a layer)
  const chunks = (p: string) => (level.current === 'base' && born.length > 12 ? [p] : [...p]);
  onMount(() => {
    if (!split || !box) return;
    const l = [...box.querySelectorAll<HTMLElement>('i')], step = Math.min(15, 190 / l.length);
    const a = l.map((x, i) => x.animate([{ opacity: 0, transform: 'translateY(-0.55em) rotate(-9deg)' }, { opacity: 1, transform: 'none' }], { duration: 420, delay: (level.current === 'base' ? 0 : LEAVE_MS) + i * step, easing: WEIGHT, fill: 'backwards' }));
    const end = () => (split = false);
    a.at(-1)!.finished.then(end, end);
    const t = setTimeout(end, 1200); // even if it never reports it ended
    return () => { clearTimeout(t); a.forEach((x) => x.cancel()); };
  });
</script>

{#if split && text === born}<span class="viewer-only">{text}</span><span aria-hidden="true" bind:this={box}>{#each words as p, k (k)}{k ? ' ' : ''}<span class="word">{#each chunks(p) as c, n (n)}<i>{c}</i>{/each}</span>{/each}</span>{:else}{text}{/if}

<style>.word { display: inline-block; white-space: nowrap; } i { display: inline-block; font-style: normal; transform-origin: 0 100%; }</style>
