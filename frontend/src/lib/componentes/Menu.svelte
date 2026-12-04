<script lang="ts" module>
  /** `no`: por qué ahora no se puede; se enseña en gris, se puede enfocar y oír, y no hace nada. */
  export interface Opcion { id: string; nombre: string; nota?: string; peligro?: boolean; no?: string | null; hacer: () => void }
</script>

<script lang="ts">
  // Un botón que abre una lista de mandos. Con teclado: flechas, inicio, fin, letra, Esc; al elegir, el foco vuelve al botón.
  import { tick } from 'svelte';
  import Icono from './Icono.svelte';
  let { nombre, opciones }: { nombre: string; opciones: Opcion[] } = $props();
  let abierto = $state(false), lista = $state<HTMLElement>(), caja = $state<HTMLElement>(), boton = $state<HTMLButtonElement>();
  const id = $props.id();
  const items = () => [...(caja?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])];
  async function abrir(ultimo = false) { abierto = true; await tick(); lista?.scrollIntoView({ block: 'nearest' }); (ultimo ? items().at(-1) : items()[0])?.focus({ preventScroll: !ultimo }); }
  function cerrar(foco = true) { abierto = false; if (foco) boton?.focus(); }
  function tecla(e: KeyboardEvent) {
    const l = items(), k = l.indexOf(document.activeElement as HTMLElement);
    const a = (n: number) => { e.preventDefault(); l[(n + l.length) % l.length]?.focus(); };
    if (e.key === 'ArrowDown') a(k + 1);
    else if (e.key === 'ArrowUp') a(k - 1);
    else if (e.key === 'Home') a(0);
    else if (e.key === 'End') a(-1);
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); cerrar(); }
    else if (e.key === 'Tab') cerrar(false);
    else if (e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.metaKey) { const n = [...l.slice(k + 1), ...l.slice(0, k + 1)].find((x) => x.textContent?.trim().toLowerCase().startsWith(e.key.toLowerCase())); if (n) { e.preventDefault(); n.focus(); } }
  }
</script>

<svelte:window onpointerdown={(e) => { if (abierto && !caja?.contains(e.target as Node)) cerrar(false); }} />

<div class="menu" bind:this={caja}>
  <button class="boton" bind:this={boton} aria-haspopup="menu" aria-expanded={abierto} aria-controls={abierto ? id : undefined}
    onclick={() => (abierto ? cerrar() : abrir())} onkeydown={(e) => { if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); void abrir(e.key === 'ArrowUp'); } }}>{nombre} <Icono n="abajo" t={16} /></button>
  {#if abierto}
    <div class="lista" {id} bind:this={lista} role="menu" tabindex="-1" aria-label={nombre} onkeydown={tecla}>
      {#each opciones as o (o.id)}<button role="menuitem" tabindex="-1" class:peligro={o.peligro && !o.no} aria-disabled={!!o.no} onclick={() => { if (o.no) return; cerrar(); o.hacer(); }}><b>{o.nombre}</b>{#if o.no || o.nota}<span>{o.no || o.nota}</span>{/if}</button>{/each}
    </div>
  {/if}
</div>

<style>
  .menu { position: relative; }
  .lista, .lista button { scroll-margin: 4.5rem 0 calc(var(--alto-abajo) + 1rem); }
  .lista { position: absolute; z-index: 30; left: 0; top: calc(100% + 0.4rem); display: grid; width: min(23rem, calc(100vw - 2 * var(--margen))); padding: 0.35rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); background: var(--fondo-2); box-shadow: 0 20px 60px #000; animation: sube var(--medio) var(--peso); }
  .lista::after { content: ''; position: absolute; top: 100%; width: 1px; height: calc(var(--alto-abajo) + 1rem); } /* al fondo de la página, que no quede bajo la barra */
  .lista button { display: grid; gap: 0.15rem; min-height: 2.75rem; align-content: center; padding: 0.55rem 0.8rem; border: 0; background: none; text-align: left; cursor: pointer; } .lista b { font-weight: 500; } .lista span { font-size: 0.82rem; color: var(--t2); line-height: 1.35; }
  .lista button:hover, .lista button:focus-visible { background: var(--velo); outline: 1px solid var(--hondo); outline-offset: -1px; } .peligro b { color: #ffb3a5; } [aria-disabled='true'] { cursor: not-allowed; } [aria-disabled='true'] b { color: var(--t3); }
  @media (max-width: 620px) { .menu { flex: 1; } .menu > .boton { width: 100%; } }
</style>
