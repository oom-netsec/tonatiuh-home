<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import Icon from './Icon.svelte';
</script>

<div class="notices no-print" role="status" aria-live="polite">
  {#each ui.notices as a (a.id)}
    <div class="warning" class:badStreams={a.badStreams}>
      <Icon n={a.badStreams ? 'down' : 'ok'} t={18} /><span>{a.text}</span>
      <button class="button floorPlan icon small" aria-label={tr('common.dismissNotice')} onclick={() => ui.remove(a.id)}><Icon n="close" t={16} /></button>
    </div>
  {/each}
</div>

<style>
  .notices { position: fixed; z-index: 95; right: var(--gutter); bottom: calc(1.5rem + env(safe-area-inset-bottom) + var(--band, 0px)); display: grid; gap: 0.6rem; width: min(26rem, calc(100vw - 2rem)); pointer-events: none; }
  .warning { pointer-events: auto; display: flex; align-items: center; gap: 0.8rem; padding: 0.5rem 0.5rem 0.5rem 1rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); background: var(--bg-2); box-shadow: 0 20px 60px #000; animation: sube var(--medium) var(--ease); }
  .warning span { flex: 1; } .warning :global(> svg) { color: var(--ok); } .badStreams { border-color: #6b352d; } .badStreams :global(> svg) { color: var(--down); }
  @media (max-width: 1080px) { .notices { bottom: calc(5.2rem + env(safe-area-inset-bottom) + var(--band, 0px)); right: 1rem; } }
  /* On iPad, on the left: each row's buttons are on the right. */
  @media (min-width: 561px) and (max-width: 1080px) { .notices { right: auto; left: 1rem; } }
</style>
