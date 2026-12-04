<script lang="ts">
  // Varias series en una gráfica. Si una no se pudo leer, las demás se ven y se dice cuál falta.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Grafica from '#lib/componentes/Grafica.svelte';
  let { l, horas = 24, rango, alto }: { l: { clave: string; nombre: string; unidad?: string }[]; horas?: number; rango?: [number, number]; alto: number } = $props();
  const r = untrack(() => { const x = l, h = horas; return usar(`series:${h}:${x.map((y) => y.clave).join()}`, async () => {
    const todas = await Promise.allSettled(x.map((y) => pedir(api.GET('/operacion/metricas/{clave}', { params: { path: { clave: y.clave }, query: { horas: h } } }))));
    const mala = todas.find((t) => t.status === 'rejected');
    if (mala && todas.every((t) => t.status === 'rejected')) throw mala.reason;
    return todas.map((t) => (t.status === 'fulfilled' ? t.value : null));
  }); });
</script>

<Cargar {r} forma="grafica">{#snippet children(s)}
  <Grafica series={s.map((serie, i) => ({ serie: serie ?? { clave: l[i]!.clave, unidad: l[i]!.unidad ?? '', porHora: false, puntos: [] }, nombre: l[i]!.nombre, unidad: l[i]!.unidad }))} {rango} decimales={0} {alto} />
  {#each l.filter((_, i) => !s[i]) as x (x.clave)}<p class="tenue">{di('operacion.pudoLeer', { nombre: x.nombre })}</p>{/each}
{/snippet}</Cargar>
