<script lang="ts" generics="T">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { Paginas } from '#lib/estado/paginas.svelte';
  let { p, vacio }: { p: Paginas<T>; vacio: string } = $props();
</script>

{#if p.error}<p class="t-aviso" role="alert">{p.error}. <button class="enlace" onclick={p.listo ? p.mas : p.empezar}>{di('comun.reintentar')}</button></p>
{:else if p.listo && !p.datos.length}<p class="vacio">{vacio}</p>
{:else if !p.listo}<p class="vacio">{di('comun.leyendo')}</p>
{:else if p.siguiente}<button class="boton" disabled={p.cargando} onclick={p.mas}>{p.cargando ? di('comun.leyendo') : di('comun.cargarMas')}</button>{/if}

<style>.boton { margin-top: 1.4rem; }</style>
