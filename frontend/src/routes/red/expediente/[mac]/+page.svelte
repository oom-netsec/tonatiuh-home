<script lang="ts">
  import { page } from '$app/state';
  import Detalle from '#lib/red/DetalleMac.svelte';
  const mac = $derived(((page.params as { mac?: string }).mac ?? '').toLowerCase());
</script>

{#key mac}<Detalle {mac} />{/key}
