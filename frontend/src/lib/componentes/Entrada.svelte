<script lang="ts">
  // Amanecer: el sol del logo se arma por capas y se abre (telón). 1.6 s, se salta con tocar o teclear, una vez por sesión del navegador.
  import { di } from '#lib/idioma/idioma.svelte';
  let { tema, alAbrir, alTerminar }: { tema: 'oro' | 'marfil'; alAbrir: () => void; alTerminar: () => void } = $props();
  const CAPAS = ['menores', 'mayores', 'anillo', 'disco', 't-izq', 't-der'] as const;
  let listas = $state(0);
  const corre = $derived(listas > CAPAS.length);
  let acabo = false;
  const terminar = () => { if (!acabo) { acabo = true; alTerminar(); } };

  const arrancar = () => listas++;
  $effect(() => { const a = setTimeout(alAbrir, 1080), t = setTimeout(terminar, 1660); return () => { clearTimeout(a); clearTimeout(t); }; });
</script>

<svelte:window onkeydown={terminar} />
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="entrada" data-corre={corre ? '' : undefined} onpointerdown={terminar}>
  <div class="escena" aria-hidden="true">
    <div class="alba"></div>
    <div class="sol">
      {#each CAPAS as c (c)}<img class={c} src="/marca/{tema}-{c}.svg" alt="" onload={arrancar} onerror={arrancar} />{/each}
    </div>
    <div class="suelo"></div>
    <div class="palabra"><img src="/marca/tonatiuh-palabra-{tema}.svg" alt="" onload={arrancar} onerror={arrancar} /></div>
  </div>
  <button class="solo-lector" onclick={terminar}>{di('comun.saltarEntrada')}</button>
</div>

<style>
  .entrada { position: fixed; inset: 0; z-index: 90; display: grid; place-items: center; background: #08080a; overflow: hidden; cursor: pointer; }
  .escena { position: relative; display: grid; justify-items: center; width: min(30rem, 72vw); }
  .sol { position: relative; width: 58%; aspect-ratio: 1; }
  .sol img { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; }
  .alba { position: absolute; left: 50%; top: 0; width: 170%; aspect-ratio: 1; translate: -50% -22%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0; }
  .suelo { width: 180%; height: 1px; margin: 2.2rem 0 1.4rem; background: var(--metal-filo); transform: scaleX(0); }
  .palabra { overflow: hidden; width: 100%; } .palabra img { display: block; width: 100%; opacity: 0; }
  [data-corre] .alba { animation: alba 1100ms var(--peso) 120ms both; }
  [data-corre] .menores { animation: giro-a 900ms var(--peso) 60ms both; }
  [data-corre] .mayores { animation: giro-b 900ms var(--peso) 140ms both; }
  [data-corre] .anillo { animation: nace 620ms var(--peso) 360ms both; }
  [data-corre] .disco { animation: nace 560ms var(--peso) 440ms both; }
  [data-corre] .t-izq { animation: de-izq 520ms var(--peso) 620ms both; }
  [data-corre] .t-der { animation: de-der 520ms var(--peso) 620ms both; }
  [data-corre] .suelo { animation: abre 760ms var(--peso) 420ms both; }
  [data-corre] .palabra img { animation: emerge 640ms var(--peso) 720ms both; }
  @keyframes alba { from { opacity: 0; transform: translateY(16%) scale(0.5); } to { opacity: 0.9; transform: none; } }
  @keyframes giro-a { from { opacity: 0; transform: rotate(-50deg) scale(0.4); } to { opacity: 1; transform: none; } }
  @keyframes giro-b { from { opacity: 0; transform: rotate(42deg) scale(0.55); } to { opacity: 1; transform: none; } }
  @keyframes nace { from { opacity: 0; transform: scale(0.7); } to { opacity: 1; transform: none; } }
  @keyframes de-izq { from { opacity: 0; transform: translateX(-9%); } to { opacity: 1; transform: none; } }
  @keyframes de-der { from { opacity: 0; transform: translateX(9%); } to { opacity: 1; transform: none; } }
  @keyframes abre { to { transform: none; } }
  @keyframes emerge { from { opacity: 0; transform: translateY(-105%); } to { opacity: 1; transform: none; } }
</style>
