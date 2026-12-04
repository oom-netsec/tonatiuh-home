<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { usarResumen } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { PISOS } from '#lib/casa/iso';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { personas }: { personas?: string[] } = $props();
  const r = usarResumen(), l = $derived((vivo.resumen ?? r.datos)?.presencia.filter((p) => !personas?.length || personas.includes(p.equipo)) ?? []);
</script>

<Cargar {r} forma="lineas" filas={2}>{#snippet children()}<ul>{#each l as p (p.equipo)}<li><Icono n={p.enCasa ? 'casa' : 'salir'} t={16} /><span class="crece">{p.nombre}</span><span class="tenue">{p.enCasa ? (PISOS.find((x) => x.id === p.piso)?.titulo ?? p.donde) : di('paneles.fuera')}</span></li>{:else}<li class="tenue">{di('paneles.sinPersonas')}</li>{/each}</ul>{/snippet}</Cargar>

<style>li { display: flex; align-items: center; gap: 0.6rem; min-height: 2rem; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } .tenue { font-size: 0.8rem; }</style>
