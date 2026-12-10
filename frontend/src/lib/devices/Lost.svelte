<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { view }: { view: string | null } = $props();
  const lost = $derived(view === null || Date.now() - new Date(view).getTime() > 864e5);
</script>

{#if lost}<p class="warning-t"><Icon n="warning" t={16} /> {tr('devices.notSeenOver24')}</p>{/if}

<style>p { display: flex; align-items: center; gap: 0.6rem; font-size: 0.88rem; }</style>
