<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { address } from '#lib/format';
  import Icon from './Icon.svelte';
  let { interfaces, nothing = tr('common.noIp') }: { interfaces: E['Interface'][]; nothing?: string } = $props();
  const d = $derived(address(interfaces));
</script>

{#if d}<span class="mono">{d.ip}</span>{#if d.note}&nbsp;<span class="dim" title={tr('common.assignedAddressNotSeen')}>{d.note}</span>{/if}{#if d.seenAt}<span class="warning-t otra"><Icon n="warning" t={14} /> {tr('common.sees', { seenAt: d.seenAt })}</span>{/if}{:else}<span class="mono">{nothing}</span>{/if}

<style>.otra { display: block; font-size: 0.82rem; }</style>
