<script lang="ts">
  import { SvelteFlowProvider } from '@xyflow/svelte';
  import type { E } from '#lib/api/client';
  import InnerEditor from './InnerEditor.svelte';
  let p: { diagram: E['Diagram']; devices: E['Device'][]; listPending: E['Pending'][]; reload: () => Promise<void> } = $props();
</script>

<SvelteFlowProvider><InnerEditor {...p} /></SvelteFlowProvider>
