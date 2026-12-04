<script lang="ts">
  // Texto para copiar con un toque. El portapapeles pide HTTPS y permiso: si no se puede, queda seleccionado.
  import { di } from '#lib/idioma/idioma.svelte';
  import Icono from './Icono.svelte';
  let { texto, nombre = '' }: { texto: string; /** qué se copia, para el lector, si hay varios */ nombre?: string } = $props();
  let caja = $state<HTMLElement>(), como = $state<'' | 'si' | 'mano'>('');
  let t: ReturnType<typeof setTimeout> | undefined;
  $effect(() => { void texto; como = ''; return () => clearTimeout(t); });
  async function copiar() {
    clearTimeout(t);
    como = '';
    try { await navigator.clipboard.writeText(texto); como = 'si'; t = setTimeout(() => (como = ''), 4000); } catch { if (caja) getSelection()?.selectAllChildren(caja); como = 'mano'; }
  }
</script>

<div class="copiar">
  <pre bind:this={caja}>{texto}</pre>
  <div class="fila"><button type="button" class="boton" onclick={copiar}><Icono n={como === 'si' ? 'ok' : 'copiar'} t={18} /> {di('comun.copiar')}{#if nombre}<span class="solo-lector"> {nombre}</span>{/if}</button><p class="nota" role="status">{como === 'si' ? di('comun.copiado') : como === 'mano' ? di('comun.copiaAMano') : ''}</p></div>
</div>

<style>
  .copiar { display: grid; gap: 0.7rem; } pre { margin: 0; padding: 0.9rem 1rem; border: 1px solid var(--filo-fuerte); background: #0a0a0c; font: 400 0.88rem/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: all; -webkit-user-select: all; } .nota { margin: 0; min-height: 1.4em; }
</style>
