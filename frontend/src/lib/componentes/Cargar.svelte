<script lang="ts" generics="T">
  // Un solo lugar para cargando, error y vacío. Si ya había datos, un error no los borra: se avisa arriba.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { ComponentProps, Snippet } from 'svelte';
  import type { Recurso } from '#lib/estado/recurso.svelte';
  import Esqueleto from './Esqueleto.svelte';
  import Icono from './Icono.svelte';
  let { r, children, vacio, esVacio = (d: T) => Array.isArray(d) && d.length === 0, filas = 4, forma }: { r: Recurso<T>; children: Snippet<[T]>; vacio?: string; esVacio?: (d: T) => boolean; filas?: number; forma?: ComponentProps<typeof Esqueleto>['forma'] } = $props();
</script>

{#if r.datos !== null}
  {#if r.error}<p class="nota-error" role="status"><Icono n="aviso" t={16} /> {di('comun.muestraUltimoLeyo', { error: r.error.message })} <button class="enlace" onclick={r.cargar}>{di('comun.reintentar')}</button></p>{/if}
  {#if vacio && esVacio(r.datos)}<p class="vacio">{vacio}</p>{:else}{@render children(r.datos)}{/if}
{:else if r.error?.estado === 404}
  <p class="vacio" role="status">{r.error.message}.</p>
{:else if r.error}
  {@const calma = r.error.estado === 503}
  <div class="error" role={calma ? 'status' : 'alert'}>
    <Icono n={calma ? 'reloj' : r.error.codigo === 'sin_red' ? 'desconocido' : 'aviso'} t={28} />
    <p>{r.error.message}</p>
    {#if r.error.idPeticion && !calma}<p class="id">{di('comun.peticion', { v1: r.error.idPeticion.slice(0, 8) })}</p>{/if}
    <button class="boton" onclick={r.cargar}>{di('comun.reintentar')}</button>
  </div>
{:else}
  <Esqueleto {forma} {filas} />
{/if}

<style>
  .error { display: grid; justify-items: start; gap: 0.75rem; padding: 2rem 0; color: var(--t2); }
  .error p { margin: 0; color: var(--t1); }
  .error .id { font: 400 0.78rem var(--mono); color: var(--t3); }
  .nota-error { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0 0 1rem; color: var(--aviso); font-size: 0.875rem; }
</style>
