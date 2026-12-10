<script lang="ts">
  // La imagen de lo que imprime. Su dirección es siempre la misma, así que se baja al cambiar de pieza; si no hay, no se enseña nada.
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  let { task }: { task: string | null } = $props();
  let src = $state(''), round = $state(0);
  $effect(() => {
    void task; void round;
    let still_there = true, u = '', t: ReturnType<typeof setTimeout> | undefined;
    request(api.GET('/devices/bambu/cover', { parseAs: 'blob' })).then((b) => { if (still_there) src = u = URL.createObjectURL(b as unknown as Blob); })
      .catch(() => { if (still_there) t = setTimeout(() => round++, 301_000); }); // el servidor no insiste en 5 min; antes contestaría lo mismo
    return () => { still_there = false; clearTimeout(t); src = ''; if (u) URL.revokeObjectURL(u); };
  });
</script>

{#if src}<img class="cover" {src} alt={task ? tr('devices.previousView', { task }) : tr('devices.preview')} />{/if}

<style>.cover { max-width: 15rem; }</style>
