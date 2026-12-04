<script lang="ts">
  // Contador corredizo: cada cifra es una tira 0–9 que se desliza con transform. Sin ciclos de dibujo propios.
  import { num } from '#lib/formato';
  let { v, d = 0, u = '', metal = false }: { v: number | null | undefined; d?: number; u?: string; metal?: boolean } = $props();
  const texto = $derived(num(v, d));
  const letras = $derived([...texto]);
  const TIRA = '0\n1\n2\n3\n4\n5\n6\n7\n8\n9';
</script>

<span class="numero">
  <span class="solo-lector">{texto}{u ? ` ${u}` : ''}</span>
  <span class="cifras" aria-hidden="true">
    {#each letras as l, i (letras.length - i)}
      {#if l >= '0' && l <= '9'}
        <span class="hueco"><span class="tira" class:metal style:transform="translateY(-{Number(l) * 10}%)">{TIRA}</span></span>
      {:else}<span class="signo" class:metal>{l}</span>{/if}
    {/each}
  </span>{#if u}<span class="unidad" aria-hidden="true">{u}</span>{/if}
</span>

<style>
  .numero { display: inline-flex; align-items: baseline; white-space: nowrap; font-family: var(--titulos); font-variant-numeric: tabular-nums lining-nums; }
  .cifras { display: inline-flex; line-height: 1.2; }
  .hueco { display: block; height: 1.2em; overflow: hidden; }
  .tira { display: block; white-space: pre; line-height: 1.2em; transition: transform 700ms var(--peso); }
  .signo { display: block; line-height: 1.2em; }
  .metal { color: transparent; background: var(--metal-cifra) 0 0 / 100% 1.2em repeat-y; background-clip: text; -webkit-background-clip: text; }
  .unidad { margin-left: 0.32em; font-family: var(--texto-f); font-size: max(0.36em, 0.75rem); font-weight: 450; letter-spacing: 0; color: var(--t2); }
</style>
