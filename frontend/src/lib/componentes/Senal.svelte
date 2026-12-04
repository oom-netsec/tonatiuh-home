<script lang="ts">
  // Señal Wi-Fi: barras + dBm + palabra; el color no es el único dato.
  import { di } from '#lib/idioma/idioma.svelte';
  import { valor } from '#lib/idioma/valores';
  import { sinDato } from '#lib/formato';
  let { rssi, calidad }: { rssi: number | null; calidad: 'buena' | 'regular' | 'mala' | null } = $props();
  const n = $derived(rssi === null ? 0 : rssi > -55 ? 4 : rssi > -65 ? 3 : rssi > -72 ? 2 : 1);
</script>

<span class="senal {calidad ?? ''}"><svg width="18" height="14" viewBox="0 0 18 14" aria-hidden="true">{#each [0, 1, 2, 3] as i (i)}<path d="M{2 + i * 4.6} 14v-{4 + i * 3.2}" class:si={i < n} />{/each}</svg>{#if rssi === null}<span class="tenue">{sinDato()}</span>{:else}<span class="nums">{di('comun.dbm', { rssi })}</span><span class="tenue">{valor(calidad) ?? ''}</span>{/if}</span>

<style>
  .senal { display: inline-flex; align-items: center; gap: 0.6rem; white-space: nowrap; } path { stroke: var(--filo-fuerte); stroke-width: 3; }
  .buena .si { stroke: var(--ok); } .regular .si { stroke: var(--aviso); } .mala .si { stroke: var(--caido); } .tenue { font-size: 0.82rem; }
</style>
