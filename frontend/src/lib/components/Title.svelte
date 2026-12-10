<script lang="ts">
  // Encabezado de cada vista: título grande, el horizonte y las vistas hermanas como texto.
  import { tr } from '#lib/language/language.svelte';
  import type { Snippet } from 'svelte';
  import { page } from '$app/state';
  import { session } from '#lib/state/session.svelte';
  import Letters from '#lib/motion/Letters.svelte';
  import { traveler } from '#lib/motion/traveler';
  import { sectionOf } from '#lib/sections';
  let { title, note, actions }: { title: string; note?: string; actions?: Snippet } = $props();
  const views = $derived((sectionOf(page.url.pathname)?.views ?? []).filter((v) => !v.operations || session.can(v.operations)));
  let strip = $state<HTMLElement>();
  $effect(() => { void page.url.pathname; const a = strip?.querySelector<HTMLElement>('[aria-current]'); if (a && strip) strip.scrollLeft = a.offsetLeft - strip.clientWidth / 2 + a.offsetWidth / 2; });
</script>

<div class="title">
  <div class="height">
    <div><h1><Letters text={title} /></h1>{#if note}<p>{note}</p>{/if}</div>
    {#if actions}<div class="actions no-print">{@render actions()}</div>{/if}
  </div>
  {#if views.length}
    <nav class="views no-print" aria-label={tr('common.views')} bind:this={strip} {@attach traveler(`vistas:${sectionOf(page.url.pathname)?.path}`)}>
      {#each views as v (v.path)}<a href={v.path} aria-current={page.url.pathname === v.path ? 'page' : undefined}>{v.name}</a>{/each}
    </nav>
  {:else}<hr class="horizon" />{/if}
</div>

<style>
  .title { padding: clamp(1.6rem, 3.6vh, 3.2rem) 0 clamp(1.2rem, 2.4vh, 2rem); }
  .height { display: flex; align-items: flex-end; justify-content: space-between; gap: 1rem 2rem; flex-wrap: wrap; margin-bottom: 1.1rem; }
  .height p { margin: 0.5rem 0 0; color: var(--t2); max-width: 42rem; }
  .actions { display: flex; flex-wrap: wrap; gap: 0.6rem; }
  .views { position: relative; display: flex; gap: clamp(1.1rem, 2vw, 2.2rem); overflow-x: auto; scrollbar-width: none; border-bottom: 1px solid var(--filo); margin-inline: calc(var(--margen) * -1); padding-inline: var(--margen); }
  .views a { position: relative; flex: none; display: flex; align-items: center; min-height: 2.75rem; color: var(--t2); text-decoration: none; font-size: 0.92rem; }
  .views a:hover { color: var(--t1); }
  .views { --viajero-y: auto auto 0; --viajero-alto: 1px; } .views a[aria-current] { color: var(--luz); }
</style>
