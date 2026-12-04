<script lang="ts">
  // Un equipo en la casa: el mismo en Base, Plus y 3D.
  import type { E } from '#lib/api/cliente';
  import { ESTADO } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  let { e, s, cerca, elegido, lado = null, tab, alTocar }: { e: E['Equipo']; s: E['Equipo']['estado']; cerca: boolean; elegido: boolean; lado?: [number, number] | null; tab: boolean; alTocar: () => void } = $props();
</script>

<button class="equipo {s}" class:cerca class:elegido class:rotulo={lado || elegido} class:movido={lado} tabindex={tab ? 0 : -1} aria-label="{e.nombre}, {ESTADO[s].toLowerCase()}" aria-pressed={elegido} onclick={alTocar}>
  <span class="pieza">{#if cerca}<Icono n={e.icono} t={14} />{/if}</span>
  <span class="letrero" style:--dx={lado && `${lado[0].toFixed(1)}px`} style:--dy={lado && `${lado[1].toFixed(1)}px`} aria-hidden="true">{#if s === 'caido' || s === 'aviso'}<Icono n={s} t={14} />{/if}{e.nombre}</span>
</button>

<style>
  .equipo { position: absolute; left: 0; top: 0; translate: -50% -50%; width: max(24px, 1.5rem); height: max(24px, 1.5rem); padding: 0; border: 0; background: none; cursor: pointer; display: grid; place-items: center; color: var(--luz); }
  .pieza { display: grid; place-items: center; width: max(9px, 0.56rem); height: max(9px, 0.56rem); rotate: 45deg; background: var(--luz); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--hondo); }
  .equipo.desconocido .pieza { background: #08080a; box-shadow: 0 0 0 1.5px var(--t3); }
  .equipo.aviso .pieza { background: var(--aviso); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--aviso); }
  .equipo.caido .pieza { background: var(--caido); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--caido); }
  .equipo:hover .pieza, .equipo.elegido .pieza { background: #fff; box-shadow: 0 0 0 2px #08080a, 0 0 0 4px var(--luz); }
  .equipo.cerca .pieza { width: max(24px, 1.5rem); height: max(24px, 1.5rem); background: #0b0b0e !important; box-shadow: 0 0 0 1px var(--hondo); color: var(--luz); }
  .equipo.cerca.caido .pieza { box-shadow: 0 0 0 1.5px var(--caido); color: var(--caido); } .equipo.cerca.aviso .pieza { box-shadow: 0 0 0 1.5px var(--aviso); color: var(--aviso); }
  .equipo.cerca.elegido .pieza { box-shadow: 0 0 0 2px var(--luz); }
  .equipo.cerca .pieza :global(svg) { rotate: -45deg; }
  .letrero { position: absolute; left: 50%; bottom: calc(100% + 1px); translate: -50% 0; display: none; align-items: center; gap: 0.35rem; padding: 0.12rem 0.5rem; background: #08080a; border: 1px solid var(--filo-fuerte); font-size: 0.75rem; white-space: nowrap; color: var(--t1); }
  .equipo.cerca .letrero { bottom: calc(100% + 10px); } .equipo.cerca .letrero { border-color: transparent; background: rgb(8 8 10 / 0.78); }
  .equipo:hover .letrero, .equipo:focus-visible .letrero, .equipo.rotulo .letrero { display: flex; }
  .equipo.movido .letrero { left: 50%; top: 50%; bottom: auto; translate: calc(-50% + var(--dx)) calc(-50% + var(--dy)); }
  .caido .letrero { border-color: var(--caido); color: #ffc9bf; } .aviso .letrero { border-color: var(--aviso); color: #ffd9b3; }
  .equipo:hover, .equipo:focus-visible { z-index: 3; }

  @container (max-width: 560px) { .letrero { font-size: 0.69rem; } }
</style>
