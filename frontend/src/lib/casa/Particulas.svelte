<script lang="ts">
  // Cada lectura real de tráfico suelta una ola de luz por los enlaces y se apaga: entre lecturas no se dibuja nada.
  import { onMount } from 'svelte';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { cuadros, largo, type Xy } from './iso';

  let { rutas, quietas = false }: { rutas: { id: string; camino: Xy[]; entra: number; sale: number }[]; quietas?: boolean } = $props();
  const CUANTAS = { base: 16, plus: 40, tresd: 0 };
  const total = $derived(nivel.sinMovimiento ? 0 : CUANTAS[nivel.actual]);
  let capa = $state<HTMLElement>();
  let previa = 0;

  export function ola() {
    if (!capa || quietas || !total || document.hidden || performance.now() - previa < 4000) return;
    const { clientWidth: an, clientHeight: al } = capa, els = [...capa.children] as HTMLElement[];
    const orden = [...rutas].sort((a, b) => b.entra + b.sale - a.entra - a.sale);
    if (!orden.length || !an) return;
    previa = performance.now();
    let fin = 0;
    els.forEach((el, i) => {
      const r = orden[i % orden.length]!, vuelta = Math.floor(i / orden.length);
      const baja = (i + vuelta) % 2 === 0 ? r.entra >= r.sale : r.entra < r.sale;
      const bps = baja ? r.entra : r.sale;
      const p = baja ? [...r.camino].reverse() : r.camino; // entra = hacia el equipo
      const dura = Math.min(3400, Math.max(900, largo(p, an, al) * (9 - Math.min(6, Math.log10(Math.max(1e3, bps)) - 3))));
      const espera = (i % orden.length) * 55 + vuelta * 620;
      el.animate(cuadros(p, an, al), { duration: dura, delay: espera, easing: 'linear', fill: 'backwards' });
      fin = Math.max(fin, dura + espera);
    });
    nivel.animando(fin);
  }

  onMount(() => {
    const t = setTimeout(ola, 1100);
    const no = [vivo.al('trafico', ola), vivo.al('resumen', ola)];
    return () => { clearTimeout(t); no.forEach((f) => f()); };
  });
</script>

<div class="particulas" bind:this={capa} aria-hidden="true">
  {#each Array(total) as _, i (i)}<i></i>{/each}
</div>

<style>
  .particulas { position: absolute; inset: 0; pointer-events: none; contain: strict; }
  i { position: absolute; left: -9px; top: -9px; width: 18px; height: 18px; background: var(--chispa) center / contain no-repeat; opacity: 0; }
</style>
