<script lang="ts">
  // Contador corredizo: cada cifra es una tira 0–9 que se desliza con transform. Sin ciclos de dibujo propios.
  import { num } from '#lib/format';
  let { v, d = 0, u = '', metal = false }: { v: number | null | undefined; d?: number; u?: string; metal?: boolean } = $props();
  const text = $derived(num(v, d));
  const letters = $derived([...text]);
  const STRIP = '0\n1\n2\n3\n4\n5\n6\n7\n8\n9';
</script>

<span class="number">
  <span class="viewer-only">{text}{u ? ` ${u}` : ''}</span>
  <span class="figures" aria-hidden="true">
    {#each letters as l, i (letters.length - i)}
      {#if l >= '0' && l <= '9'}
        <span class="gap"><span class="strip" class:metal style:transform="translateY(-{Number(l) * 10}%)">{STRIP}</span></span>
      {:else}<span class="sign" class:metal>{l}</span>{/if}
    {/each}
  </span>{#if u}<span class="unit" aria-hidden="true">{u}</span>{/if}
</span>

<style>
  .number { display: inline-flex; align-items: baseline; white-space: nowrap; font-family: var(--titulos); font-variant-numeric: tabular-nums lining-nums; }
  .figures { display: inline-flex; line-height: 1.2; }
  .gap { display: block; height: 1.2em; overflow: hidden; }
  .strip { display: block; white-space: pre; line-height: 1.2em; transition: transform 700ms var(--peso); }
  .sign { display: block; line-height: 1.2em; }
  .metal { color: transparent; background: var(--metal-cifra) 0 0 / 100% 1.2em repeat-y; background-clip: text; -webkit-background-clip: text; }
  .unit { margin-left: 0.32em; font-family: var(--texto-f); font-size: max(0.36em, 0.75rem); font-weight: 450; letter-spacing: 0; color: var(--t2); }
</style>
