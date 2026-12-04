<script lang="ts">
  // Encabezado de cada vista: título grande, el horizonte y las vistas hermanas como texto.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { Snippet } from 'svelte';
  import { page } from '$app/state';
  import { sesion } from '#lib/estado/sesion.svelte';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { viajero } from '#lib/movimiento/viajero';
  import { seccionDe } from '#lib/secciones';
  let { titulo, nota, acciones }: { titulo: string; nota?: string; acciones?: Snippet } = $props();
  const vistas = $derived((seccionDe(page.url.pathname)?.vistas ?? []).filter((v) => !v.operacion || sesion.puede(v.operacion)));
  let tira = $state<HTMLElement>();
  $effect(() => { void page.url.pathname; const a = tira?.querySelector<HTMLElement>('[aria-current]'); if (a && tira) tira.scrollLeft = a.offsetLeft - tira.clientWidth / 2 + a.offsetWidth / 2; });
</script>

<div class="titulo">
  <div class="alto">
    <div><h1><Letras texto={titulo} /></h1>{#if nota}<p>{nota}</p>{/if}</div>
    {#if acciones}<div class="acciones no-imprime">{@render acciones()}</div>{/if}
  </div>
  {#if vistas.length}
    <nav class="vistas no-imprime" aria-label={di('comun.vistas')} bind:this={tira} {@attach viajero(`vistas:${seccionDe(page.url.pathname)?.ruta}`)}>
      {#each vistas as v (v.ruta)}<a href={v.ruta} aria-current={page.url.pathname === v.ruta ? 'page' : undefined}>{v.nombre}</a>{/each}
    </nav>
  {:else}<hr class="horizonte" />{/if}
</div>

<style>
  .titulo { padding: clamp(1.6rem, 3.6vh, 3.2rem) 0 clamp(1.2rem, 2.4vh, 2rem); }
  .alto { display: flex; align-items: flex-end; justify-content: space-between; gap: 1rem 2rem; flex-wrap: wrap; margin-bottom: 1.1rem; }
  .alto p { margin: 0.5rem 0 0; color: var(--t2); max-width: 42rem; }
  .acciones { display: flex; flex-wrap: wrap; gap: 0.6rem; }
  .vistas { position: relative; display: flex; gap: clamp(1.1rem, 2vw, 2.2rem); overflow-x: auto; scrollbar-width: none; border-bottom: 1px solid var(--filo); margin-inline: calc(var(--margen) * -1); padding-inline: var(--margen); }
  .vistas a { position: relative; flex: none; display: flex; align-items: center; min-height: 2.75rem; color: var(--t2); text-decoration: none; font-size: 0.92rem; }
  .vistas a:hover { color: var(--t1); }
  .vistas { --viajero-y: auto auto 0; --viajero-alto: 1px; } .vistas a[aria-current] { color: var(--luz); }
</style>
