<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { usarDiagrama, usarEquipos, usarResumen } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { PISOS } from '#lib/casa/iso';
  import CasaIso from '#lib/casa/CasaIso.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { piso }: { piso: string | null } = $props();
  const eq = usarEquipos(), d = usarDiagrama(), r = usarResumen();
  const estadoDe = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado;
  const hay = $derived(piso === null || PISOS.some((p) => p.id === piso));
</script>

{#if hay}<div class="m"><CasaIso equipos={eq.datos ?? []} enlaces={d.datos?.enlaces} trafico={(vivo.resumen ?? r.datos)?.trafico} {estadoDe} {piso} sinMandos /></div>{:else}<p class="apunte"><Icono n="desconocido" t={16} /> {di('paneles.pisoNoExiste')}</p>{/if}

<style>.m { height: 100%; min-height: 0; }</style>
