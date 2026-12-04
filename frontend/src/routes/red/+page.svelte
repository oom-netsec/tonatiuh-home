<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { usarDiagrama, usarEquipos, usarPorAprobar } from '#lib/estado/lecturas';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const d = usarDiagrama(), eq = usarEquipos(), pa = usarPorAprobar();
</script>

<Titulo titulo={di('red.red')} />
<Cargar r={d} forma="mapa">
  {#snippet children(diagrama)}
    {#await import('#lib/red/Editor.svelte')}<p class="vacio">{di('red.abriendoDiagrama')}</p>{:then m}
      <m.default {diagrama} equipos={eq.datos ?? []} porAprobar={pa.datos ?? []} recargar={d.cargar} />
    {:catch}<p class="vacio">{di('red.pudoAbrirDiagramaRecarga')}</p>{/await}
  {/snippet}
</Cargar>
