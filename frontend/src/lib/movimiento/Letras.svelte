<script lang="ts">
  // Un título que cae letra por letra al entrar. El lector de pantalla oye el título entero; al terminar vuelve a ser texto normal.
  import { onMount, untrack } from 'svelte';
  import { coreografia } from './coreografia';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { DEJA, PESO } from './tiempos';
  let { texto }: { texto: string } = $props();
  const nace = untrack(() => texto);
  let partido = $state(coreografia.abierta && !nivel.sinMovimiento && !coreografia.corta && nace.trim().length > 0 && nace.length <= 34);
  let caja = $state<HTMLElement>();
  const palabras = nace.split(' ');
  // en Base, hasta doce letras; un título más largo cae por palabras (cada letra es una capa)
  const trozos = (p: string) => (nivel.actual === 'base' && nace.length > 12 ? [p] : [...p]);
  onMount(() => {
    if (!partido || !caja) return;
    const l = [...caja.querySelectorAll<HTMLElement>('i')], paso = Math.min(15, 190 / l.length);
    const a = l.map((x, i) => x.animate([{ opacity: 0, transform: 'translateY(-0.55em) rotate(-9deg)' }, { opacity: 1, transform: 'none' }], { duration: 420, delay: (nivel.actual === 'base' ? 0 : DEJA) + i * paso, easing: PESO, fill: 'backwards' }));
    const fin = () => (partido = false);
    a.at(-1)!.finished.then(fin, fin);
    const t = setTimeout(fin, 1200); // aunque nunca avise que terminó
    return () => { clearTimeout(t); a.forEach((x) => x.cancel()); };
  });
</script>

{#if partido && texto === nace}<span class="solo-lector">{texto}</span><span aria-hidden="true" bind:this={caja}>{#each palabras as p, k (k)}{k ? ' ' : ''}<span class="palabra">{#each trozos(p) as c, n (n)}<i>{c}</i>{/each}</span>{/each}</span>{:else}{texto}{/if}

<style>.palabra { display: inline-block; white-space: nowrap; } i { display: inline-block; font-style: normal; transform-origin: 0 100%; }</style>
