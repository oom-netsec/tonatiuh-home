<script lang="ts">
  // Which switch is shown. With only one it doesn't appear: the screen stays as always.
  import { tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import { chosen, MAIN } from './switches';
  import { useSwitches } from '#lib/state/readings';
  const r = useSwitches(), current = chosen(page.url) ?? MAIN;
  /** The same screen on another switch; the chosen port belongs to this one and is not carried over. */
  const a = (key: string) => { const q = new URLSearchParams(page.url.search); q.delete('port'); if (key === MAIN) q.delete('switch'); else q.set('switch', key); const s = q.toString(); return s ? `${page.url.pathname}?${s}` : page.url.pathname; };
</script>

{#if (r.data?.length ?? 0) > 1}
  <nav class="switches" aria-label={tr('network.switches')}>
    {#each r.data! as s (s.key)}<a href={a(s.key)} aria-current={s.key === current ? 'page' : undefined}>{s.name}</a>{/each}
  </nav>
{/if}

<style>
  .switches { display: flex; flex-wrap: wrap; gap: 0.4rem; margin: -0.6rem 0 1.6rem; }
  a { display: inline-flex; align-items: center; min-height: 2.75rem; padding: 0 1rem; border: 1px solid var(--edge); border-radius: var(--cut); color: var(--t2); text-decoration: none; }
  a:hover { border-color: var(--edge-strong); color: var(--t1); }
  a[aria-current='page'] { border-color: var(--metal); background: var(--veil); color: var(--t1); }
</style>
