<script lang="ts">
  // Qué switch se ve (contrato 1.12). Con uno solo no aparece: la pantalla queda como siempre.
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import { elegido, PRINCIPAL } from './switches';
  import { usarSwitches } from '#lib/estado/lecturas';
  const r = usarSwitches(), actual = elegido(page.url) ?? PRINCIPAL;
  /** La misma pantalla en otro switch; el puerto elegido es de este, no se lleva. */
  const a = (clave: string) => { const q = new URLSearchParams(page.url.search); q.delete('puerto'); if (clave === PRINCIPAL) q.delete('switch'); else q.set('switch', clave); const s = q.toString(); return s ? `${page.url.pathname}?${s}` : page.url.pathname; };
</script>

{#if (r.datos?.length ?? 0) > 1}
  <nav class="switches" aria-label={di('red.switches')}>
    {#each r.datos! as s (s.clave)}<a href={a(s.clave)} aria-current={s.clave === actual ? 'page' : undefined}>{s.nombre}</a>{/each}
  </nav>
{/if}

<style>
  .switches { display: flex; flex-wrap: wrap; gap: 0.4rem; margin: -0.6rem 0 1.6rem; }
  a { display: inline-flex; align-items: center; min-height: 2.75rem; padding: 0 1rem; border: 1px solid var(--filo); border-radius: var(--corte); color: var(--t2); text-decoration: none; }
  a:hover { border-color: var(--filo-fuerte); color: var(--t1); }
  a[aria-current='page'] { border-color: var(--metal); background: var(--velo); color: var(--t1); }
</style>
