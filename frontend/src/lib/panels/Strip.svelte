<script lang="ts">
  // Los paneles de la cuenta, sobre Casa. Sin paneles no hay tira: la portada queda como siempre.
  import { tr } from '#lib/language/language.svelte';
  import { panelPath, usePanels } from '#lib/state/panels';
  import Icon from '#lib/components/Icon.svelte';
  import { SCENE_STROKE } from './strokes';
  let { current = null }: { current?: string | null } = $props();
  const r = usePanels();
</script>

{#if r.data?.panels.length}
  <nav class="panels-strip no-print" aria-label={tr('common.myPanels')}>
    <a href="/" aria-current={current === null ? 'page' : undefined}>{tr('common.home')}</a>
    {#each r.data.panels as p (p.id)}<a href={panelPath(p.id)} aria-current={current === p.id ? 'page' : undefined}>{#if p.scene}<Icon n={SCENE_STROKE[p.scene.icon] ?? 'sun'} t={15} />{/if} {p.name}</a>{/each}
  </nav>
{/if}

<style>
  .panels-strip { position: relative; z-index: 3; display: flex; gap: clamp(1.1rem, 2vw, 2.2rem); overflow-x: auto; scrollbar-width: none; border-bottom: 1px solid var(--filo); margin-inline: calc(var(--margen) * -1); padding-inline: var(--margen); }
  a { flex: none; display: flex; align-items: center; gap: 0.4rem; min-height: 2.75rem; color: var(--t2); text-decoration: none; font-size: 0.92rem; border-bottom: 1px solid transparent; } a:hover { color: var(--t1); } a[aria-current] { color: var(--luz); border-color: var(--luz); }
</style>
