<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import Series from '#lib/operacion/Series.svelte';
  let { equipo }: { equipo: string } = $props();
</script>

<Series l={[{ clave: `pc.${equipo}.cpu`, nombre: di('equipos.procesador') }, { clave: `pc.${equipo}.ram`, nombre: di('equipos.memoria') }]} rango={[0, 100]} alto={8} />
