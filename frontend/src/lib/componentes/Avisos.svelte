<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import Icono from './Icono.svelte';
</script>

<div class="avisos no-imprime" role="status" aria-live="polite">
  {#each ui.avisos as a (a.id)}
    <div class="aviso" class:mal={a.mal}>
      <Icono n={a.mal ? 'caido' : 'ok'} t={18} /><span>{a.texto}</span>
      <button class="boton plano icono chico" aria-label={di('comun.quitarAviso')} onclick={() => ui.quitar(a.id)}><Icono n="cerrar" t={16} /></button>
    </div>
  {/each}
</div>

<style>
  .avisos { position: fixed; z-index: 95; right: var(--margen); bottom: calc(1.5rem + env(safe-area-inset-bottom) + var(--franja, 0px)); display: grid; gap: 0.6rem; width: min(26rem, calc(100vw - 2rem)); pointer-events: none; }
  .aviso { pointer-events: auto; display: flex; align-items: center; gap: 0.8rem; padding: 0.5rem 0.5rem 0.5rem 1rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); background: var(--fondo-2); box-shadow: 0 20px 60px #000; animation: sube var(--medio) var(--peso); }
  .aviso span { flex: 1; } .aviso :global(> svg) { color: var(--ok); } .mal { border-color: #6b352d; } .mal :global(> svg) { color: var(--caido); }
  @media (max-width: 1080px) { .avisos { bottom: calc(5.2rem + env(safe-area-inset-bottom) + var(--franja, 0px)); right: 1rem; } }
  /* En iPad, a la izquierda: los botones de cada fila van a la derecha. */
  @media (min-width: 561px) and (max-width: 1080px) { .avisos { right: auto; left: 1rem; } }
</style>
