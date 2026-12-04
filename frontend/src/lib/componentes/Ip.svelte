<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { direccion } from '#lib/formato';
  import Icono from './Icono.svelte';
  let { interfaces, nada = di('comun.sinIp') }: { interfaces: E['Interfaz'][]; nada?: string } = $props();
  const d = $derived(direccion(interfaces));
</script>

{#if d}<span class="mono">{d.ip}</span>{#if d.nota}&nbsp;<span class="tenue" title={di('comun.leTocaAhoraVe')}>{d.nota}</span>{/if}{#if d.veEn}<span class="t-aviso otra"><Icono n="aviso" t={14} /> {di('comun.ve', { veEn: d.veEn })}</span>{/if}{:else}<span class="mono">{nada}</span>{/if}

<style>.otra { display: block; font-size: 0.82rem; }</style>
