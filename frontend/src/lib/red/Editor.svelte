<script lang="ts">
  import { SvelteFlowProvider } from '@xyflow/svelte';
  import type { E } from '#lib/api/cliente';
  import EditorDentro from './EditorDentro.svelte';
  let p: { diagrama: E['Diagrama']; equipos: E['Equipo'][]; porAprobar: E['PorAprobar'][]; recargar: () => Promise<void> } = $props();
</script>

<SvelteFlowProvider><EditorDentro {...p} /></SvelteFlowProvider>
