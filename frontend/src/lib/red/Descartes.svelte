<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  let { puerto, nombre }: { puerto: string; nombre: string } = $props();
  const r = untrack(() => { const clave = `sw.${puerto}.descartes`; return usar(`metrica:${clave}:24`, () => pedir(api.GET('/operacion/metricas/{clave}', { params: { path: { clave }, query: { horas: 24 } } }))); });
</script>

<p class="tenue">{di('red.descartesHoraPaquetesSwitch', { nombre, puerto })}</p>
<Cargar {r} forma="grafica">{#snippet children(s)}<Grafica series={[{ nombre: di('red.descartes'), serie: s }]} unidad={di('red.porHora')} decimales={0} alto={8} />{/snippet}</Cargar>
