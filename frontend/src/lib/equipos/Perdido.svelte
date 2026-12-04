<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { vista }: { vista: string | null } = $props();
  const perdido = $derived(vista === null || Date.now() - new Date(vista).getTime() > 864e5);
</script>

{#if perdido}<p class="t-aviso"><Icono n="aviso" t={16} /> {di('equipos.haVistoMas24')}</p>{/if}

<style>p { display: flex; align-items: center; gap: 0.6rem; font-size: 0.88rem; }</style>
