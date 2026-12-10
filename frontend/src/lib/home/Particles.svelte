<script lang="ts">
  // Cada lectura real de tráfico suelta una ola de luz por los enlaces y se apaga: entre lecturas no se dibuja nada.
  import { onMount } from 'svelte';
  import { level } from '#lib/state/level.svelte';
  import { live } from '#lib/state/live.svelte';
  import { frames, length, type Xy } from './iso';

  let { routes, still = false }: { routes: { id: string; path: Xy[]; enters: number; exits: number }[]; still?: boolean } = $props();
  const COUNT = { base: 16, plus: 40, '3d': 0 };
  const total = $derived(level.noMotion ? 0 : COUNT[level.current]);
  let layer = $state<HTMLElement>();
  let previous = 0;

  export function wave() {
    if (!layer || still || !total || document.hidden || performance.now() - previous < 4000) return;
    const { clientWidth: an, clientHeight: al } = layer, els = [...layer.children] as HTMLElement[];
    const order = [...routes].sort((a, b) => b.enters + b.exits - a.enters - a.exits);
    if (!order.length || !an) return;
    previous = performance.now();
    let end = 0;
    els.forEach((el, i) => {
      const r = order[i % order.length]!, round = Math.floor(i / order.length);
      const low = (i + round) % 2 === 0 ? r.enters >= r.exits : r.enters < r.exits;
      const bps = low ? r.enters : r.exits;
      const p = low ? [...r.path].reverse() : r.path; // entra = hacia el equipo
      const lasts = Math.min(3400, Math.max(900, length(p, an, al) * (9 - Math.min(6, Math.log10(Math.max(1e3, bps)) - 3))));
      const wait = (i % order.length) * 55 + round * 620;
      el.animate(frames(p, an, al), { duration: lasts, delay: wait, easing: 'linear', fill: 'backwards' });
      end = Math.max(end, lasts + wait);
    });
    level.animating(end);
  }

  onMount(() => {
    const t = setTimeout(wave, 1100);
    const not = [live.al('traffic', wave), live.al('summary', wave)];
    return () => { clearTimeout(t); not.forEach((f) => f()); };
  });
</script>

<div class="particles" bind:this={layer} aria-hidden="true">
  {#each Array(total) as _, i (i)}<i></i>{/each}
</div>

<style>
  .particles { position: absolute; inset: 0; pointer-events: none; contain: strict; }
  i { position: absolute; left: -9px; top: -9px; width: 18px; height: 18px; background: var(--chispa) center / contain no-repeat; opacity: 0; }
</style>
