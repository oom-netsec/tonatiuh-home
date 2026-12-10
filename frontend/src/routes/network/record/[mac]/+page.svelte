<script lang="ts">
  import { page } from '$app/state';
  import Detail from '#lib/network/MacDetail.svelte';
  const mac = $derived(((page.params as { mac?: string }).mac ?? '').toLowerCase());
</script>

{#key mac}<Detail {mac} />{/key}
