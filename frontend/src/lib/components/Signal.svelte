<script lang="ts">
  // Señal Wi-Fi: barras + dBm + palabra; el color no es el único dato.
  import { tr } from '#lib/language/language.svelte';
  import { value } from '#lib/language/values';
  import { noValue } from '#lib/format';
  let { rssi, quality }: { rssi: number | null; quality: 'good' | 'regular' | 'bad' | null } = $props();
  const n = $derived(rssi === null ? 0 : rssi > -55 ? 4 : rssi > -65 ? 3 : rssi > -72 ? 2 : 1);
</script>

<span class="signal {quality ?? ''}"><svg width="18" height="14" viewBox="0 0 18 14" aria-hidden="true">{#each [0, 1, 2, 3] as i (i)}<path d="M{2 + i * 4.6} 14v-{4 + i * 3.2}" class:yes={i < n} />{/each}</svg>{#if rssi === null}<span class="dim">{noValue()}</span>{:else}<span class="nums">{tr('common.dbm', { rssi })}</span><span class="dim">{value(quality) ?? ''}</span>{/if}</span>

<style>
  .signal { display: inline-flex; align-items: center; gap: 0.6rem; white-space: nowrap; } path { stroke: var(--filo-fuerte); stroke-width: 3; }
  .good .yes { stroke: var(--ok); } .regular .yes { stroke: var(--aviso); } .bad .yes { stroke: var(--caido); } .dim { font-size: 0.82rem; }
</style>
