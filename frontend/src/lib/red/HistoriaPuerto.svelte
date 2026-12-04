<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  import { page } from '$app/state';
  import { deSw, elegido, llave } from './switches';
  let { puerto }: { puerto: string } = $props();
  const p = untrack(() => puerto); // se monta uno por puerto ({#key})
  const sw = elegido(page.url), r = usar(llave(`puerto:${p}`, sw), () => pedir(api.GET('/red/switch/puertos/{puerto}', { params: { path: { puerto: p }, query: { horas: 24, ...deSw(sw) } } })), 'switch');
</script>

<Cargar {r} forma="grafica">{#snippet children(d)}<Grafica series={d.serie.map((serie, i) => ({ nombre: i ? di('red.sale') : di('red.entra'), serie }))} escala={(v) => v / 1e6} unidad="Mb/s" decimales={2} />{/snippet}</Cargar>
