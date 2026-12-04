<script lang="ts">
  import { page } from '$app/state';
  import Expediente from '#lib/equipos/Expediente.svelte';
</script>

{#key page.params.id}<Expediente id={page.params.id ?? ''} />{/key}
