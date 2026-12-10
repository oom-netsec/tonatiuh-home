<script lang="ts">
  import { page } from '$app/state';
  import Record from '#lib/devices/Record.svelte';
</script>

{#key page.params.id}<Record id={page.params.id ?? ''} />{/key}
