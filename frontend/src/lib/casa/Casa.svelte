<script lang="ts">
  // Elige cómo se ve la casa según el nivel. El 3D se baja solo cuando el aparato ya demostró que puede.
  import type { E } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import CasaIso from './CasaIso.svelte';
  import { casa } from './iso';
  interface Props { equipos: E['Equipo'][]; enlaces?: E['Enlace'][]; trafico?: E['Resumen']['trafico']; estadoDe: (e: E['Equipo']) => E['Equipo']['estado']; piso?: string | null; elegido?: string | null; sinMandos?: boolean }
  let { piso = $bindable(null), elegido = $bindable(null), ...resto }: Props = $props();
  const tresd = $derived(nivel.actual === 'tresd' && casa.pisos.length > 0); // sin plano, la isométrica dice cómo poner uno
</script>

{#if tresd}
  {#await import('./Casa3D.svelte')}
    <CasaIso {...resto} bind:piso bind:elegido />
  {:then m}
    <m.default {...resto} bind:piso bind:elegido />
  {:catch}
    <CasaIso {...resto} bind:piso bind:elegido />
  {/await}
{:else}
  <CasaIso {...resto} bind:piso bind:elegido />
{/if}
