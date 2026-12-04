<script lang="ts">
  // Los paneles de la cuenta, sobre Casa. Sin paneles no hay tira: la portada queda como siempre.
  import { di } from '#lib/idioma/idioma.svelte';
  import { rutaPanel, usarPaneles } from '#lib/estado/paneles';
  import Icono from '#lib/componentes/Icono.svelte';
  import { TRAZO_ESCENA } from './trazos';
  let { actual = null }: { actual?: string | null } = $props();
  const r = usarPaneles();
</script>

{#if r.datos?.paneles.length}
  <nav class="tira-paneles no-imprime" aria-label={di('comun.misPaneles')}>
    <a href="/" aria-current={actual === null ? 'page' : undefined}>{di('comun.casa')}</a>
    {#each r.datos.paneles as p (p.id)}<a href={rutaPanel(p.id)} aria-current={actual === p.id ? 'page' : undefined}>{#if p.escena}<Icono n={TRAZO_ESCENA[p.escena.icono] ?? 'sol'} t={15} />{/if} {p.nombre}</a>{/each}
  </nav>
{/if}

<style>
  .tira-paneles { position: relative; z-index: 3; display: flex; gap: clamp(1.1rem, 2vw, 2.2rem); overflow-x: auto; scrollbar-width: none; border-bottom: 1px solid var(--filo); margin-inline: calc(var(--margen) * -1); padding-inline: var(--margen); }
  a { flex: none; display: flex; align-items: center; gap: 0.4rem; min-height: 2.75rem; color: var(--t2); text-decoration: none; font-size: 0.92rem; border-bottom: 1px solid transparent; } a:hover { color: var(--t1); } a[aria-current] { color: var(--luz); border-color: var(--luz); }
</style>
