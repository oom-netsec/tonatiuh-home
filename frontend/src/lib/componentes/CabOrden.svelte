<script lang="ts" generics="T">
  // El encabezado de una columna ordenable (1.20): asc → desc → sin orden, con su flecha; aria-sort solo en la ordenada.
  // En fichas (teléfono) el encabezado no se ve: su botón sale del tabulador y se ordena con «Ordenar por».
  import type { Snippet } from 'svelte';
  import { idioma } from '#lib/idioma/idioma.svelte';
  import type { Orden } from './orden.svelte';
  import { fichas } from './fichas.svelte';
  let { o, k, clase = '', children }: { o: Orden<T>; k: string; clase?: string; children: Snippet } = $props();
  const s = $derived(o.aria(k));
  let rotulo = $state<HTMLElement>();
  $effect(() => { void idioma.actual; const t = rotulo?.textContent?.trim(); if (t && o.nombres[k] !== t) o.nombres[k] = t; });
</script>

<th class={clase} aria-sort={s === 'none' ? undefined : s}><button type="button" class="orden" tabindex={fichas.current ? -1 : undefined} onclick={() => o.alternar(k)}><span bind:this={rotulo}>{@render children()}</span><span class="flecha" class:puesta={s !== 'none'} aria-hidden="true">{s === 'ascending' ? '▲' : s === 'descending' ? '▼' : '↕'}</span></button></th>

<style>
  .orden { all: unset; display: inline-flex; align-items: center; gap: 0.35rem; min-height: 24px; cursor: pointer; color: inherit; font: inherit; text-transform: inherit; letter-spacing: inherit; }
  .orden:focus-visible { outline: 2px solid var(--luz); outline-offset: 2px; }
  th.der .orden { flex-direction: row; justify-content: flex-end; width: 100%; }
  .flecha { font-size: 0.7em; color: var(--t3); } .flecha.puesta { color: var(--luz); }
</style>
