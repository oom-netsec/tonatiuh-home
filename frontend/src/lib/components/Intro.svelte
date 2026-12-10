<script lang="ts">
  // Amanecer: el sol del logo se arma por capas y se abre (telón). 1.6 s, se salta con tocar o teclear, una vez por sesión del navegador.
  import { tr } from '#lib/language/language.svelte';
  let { theme, onOpen, onFinish }: { theme: 'gold' | 'ivory'; onOpen: () => void; onFinish: () => void } = $props();
  const LAYERS = ['minor', 'major', 'ring', 'disk', 'left-t', 'right-t'] as const;
  let lists = $state(0);
  const running = $derived(lists > LAYERS.length);
  let finished = false;
  const finish = () => { if (!finished) { finished = true; onFinish(); } };

  const start = () => lists++;
  $effect(() => { const a = setTimeout(onOpen, 1080), t = setTimeout(finish, 1660); return () => { clearTimeout(a); clearTimeout(t); }; });
</script>

<svelte:window onkeydown={finish} />
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="entrance" data-running={running ? '' : undefined} onpointerdown={finish}>
  <div class="scene" aria-hidden="true">
    <div class="dawn"></div>
    <div class="sun">
      {#each LAYERS as c (c)}<img class={c} src="/marca/{theme}-{c}.svg" alt="" onload={start} onerror={start} />{/each}
    </div>
    <div class="ground"></div>
    <div class="word"><img src="/marca/tonatiuh-word-{theme}.svg" alt="" onload={start} onerror={start} /></div>
  </div>
  <button class="viewer-only" onclick={finish}>{tr('common.skipIntro')}</button>
</div>

<style>
  .entrance { position: fixed; inset: 0; z-index: 90; display: grid; place-items: center; background: #08080a; overflow: hidden; cursor: pointer; }
  .scene { position: relative; display: grid; justify-items: center; width: min(30rem, 72vw); }
  .sun { position: relative; width: 58%; aspect-ratio: 1; }
  .sun img { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; }
  .dawn { position: absolute; left: 50%; top: 0; width: 170%; aspect-ratio: 1; translate: -50% -22%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0; }
  .ground { width: 180%; height: 1px; margin: 2.2rem 0 1.4rem; background: var(--metal-filo); transform: scaleX(0); }
  .word { overflow: hidden; width: 100%; } .word img { display: block; width: 100%; opacity: 0; }
  [data-running] .dawn { animation: alba 1100ms var(--peso) 120ms both; }
  [data-running] .minor { animation: giro-a 900ms var(--peso) 60ms both; }
  [data-running] .major { animation: giro-b 900ms var(--peso) 140ms both; }
  [data-running] .ring { animation: nace 620ms var(--peso) 360ms both; }
  [data-running] .disk { animation: nace 560ms var(--peso) 440ms both; }
  [data-running] .left-t { animation: de-izq 520ms var(--peso) 620ms both; }
  [data-running] .right-t { animation: de-der 520ms var(--peso) 620ms both; }
  [data-running] .ground { animation: abre 760ms var(--peso) 420ms both; }
  [data-running] .word img { animation: emerge 640ms var(--peso) 720ms both; }
  @keyframes alba { from { opacity: 0; transform: translateY(16%) scale(0.5); } to { opacity: 0.9; transform: none; } }
  @keyframes giro-a { from { opacity: 0; transform: rotate(-50deg) scale(0.4); } to { opacity: 1; transform: none; } }
  @keyframes giro-b { from { opacity: 0; transform: rotate(42deg) scale(0.55); } to { opacity: 1; transform: none; } }
  @keyframes nace { from { opacity: 0; transform: scale(0.7); } to { opacity: 1; transform: none; } }
  @keyframes de-izq { from { opacity: 0; transform: translateX(-9%); } to { opacity: 1; transform: none; } }
  @keyframes de-der { from { opacity: 0; transform: translateX(9%); } to { opacity: 1; transform: none; } }
  @keyframes abre { to { transform: none; } }
  @keyframes emerge { from { opacity: 0; transform: translateY(-105%); } to { opacity: 1; transform: none; } }
</style>
