<script lang="ts">
  // La imagen de lo que imprime. Su dirección es siempre la misma, así que se baja al cambiar de pieza; si no hay, no se enseña nada.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  let { tarea }: { tarea: string | null } = $props();
  let src = $state(''), vuelta = $state(0);
  $effect(() => {
    void tarea; void vuelta;
    let sigue = true, u = '', t: ReturnType<typeof setTimeout> | undefined;
    pedir(api.GET('/equipos/bambu/portada', { parseAs: 'blob' })).then((b) => { if (sigue) src = u = URL.createObjectURL(b as unknown as Blob); })
      .catch(() => { if (sigue) t = setTimeout(() => vuelta++, 301_000); }); // el servidor no insiste en 5 min; antes contestaría lo mismo
    return () => { sigue = false; clearTimeout(t); src = ''; if (u) URL.revokeObjectURL(u); };
  });
</script>

{#if src}<img class="portada" {src} alt={tarea ? di('equipos.vistaPreviaDe', { tarea }) : di('equipos.vistaPrevia')} />{/if}

<style>.portada { max-width: 15rem; }</style>
