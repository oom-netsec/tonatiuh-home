<script lang="ts">
  // Las que se leen juntas: clientes por punto, switch, y el canal de cada punto en sus dos bandas.
  import { di } from '#lib/idioma/idioma.svelte';
  import Series from './Series.svelte';
  let { claves, horas }: { claves: string[]; horas: number } = $props();
  const grupos = $derived.by(() => {
    const r: { titulo: string; l: { clave: string; nombre: string; unidad?: string }[]; pct?: boolean }[] = [];
    const cl = claves.flatMap((k) => { const m = /^ap\.([^.]+)\.clientes$/.exec(k); return m ? [{ clave: k, nombre: m[1]!, unidad: di('comun.v_clientes') }] : []; });
    const partes = Math.ceil(cl.length / 4), de = Math.ceil(cl.length / partes); // hasta cuatro por gráfica, que es lo que se distingue, y repartidas: ninguna sola
    for (let k = 0; k < partes; k++) r.push({ titulo: partes > 1 ? di('operacion.clientesPuntoAccesoParte', { parte: k + 1, partes }) : di('operacion.clientesPuntoAcceso'), l: cl.slice(k * de, (k + 1) * de) });
    const sw = [{ clave: 'sw.temperatura', nombre: di('operacion.temperatura'), unidad: '°C' }, { clave: 'sw.cpu', nombre: di('operacion.procesador'), unidad: '%' }].filter((x) => claves.includes(x.clave));
    if (sw.length) r.push({ titulo: di('operacion.switchTemperaturaProcesador'), l: sw });
    const ap = new Map<string, { clave: string; nombre: string; unidad: string }[]>();
    for (const k of claves) { const m = /^ap\.([^.]+)\.([0-9.]+)\.uso_canal$/.exec(k); if (m) ap.set(m[1]!, [...(ap.get(m[1]!) ?? []), { clave: k, nombre: `${m[2]} GHz`, unidad: '%' }]); }
    for (const [n, l] of ap) r.push({ titulo: di('operacion.usoCanal', { v1: n }), l, pct: true });
    return r;
  });
</script>

<div class="juntas">
  {#each grupos as g (g.titulo)}<section><h2>{g.titulo}</h2>{#key `${horas} ${g.l.map((x) => x.clave).join()}`}<Series l={g.l} {horas} rango={g.pct ? [0, 100] : undefined} alto={10} />{/key}</section>{/each}
</div>

<style>.juntas { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 30rem), 1fr)); gap: 3rem clamp(2rem, 4vw, 4.5rem); margin-top: 3.4rem; } h2 { margin-bottom: 1rem; }</style>
