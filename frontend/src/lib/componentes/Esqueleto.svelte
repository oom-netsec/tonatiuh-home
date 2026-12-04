<script lang="ts">
  // Lo que va a llegar, con su forma. Una luz lo recorre una sola vez: si tarda más, se queda quieto.
  import { di } from '#lib/idioma/idioma.svelte';
  let { forma = 'lineas', filas = 4 }: { forma?: 'lineas' | 'tabla' | 'cifras' | 'tarjetas' | 'grafica' | 'mapa'; filas?: number } = $props();
</script>

<div class="esqueleto {forma}" aria-busy="true" aria-label={di('comun.cargando')} data-quieta>
  {#if forma === 'tabla'}{#each Array(filas) as _, i (i)}<div class="renglon"><b></b><span></span><span></span><span></span></div>{/each}
  {:else if forma === 'cifras'}{#each Array(4) as _, i (i)}<div class="cifra"><span></span><b></b></div>{/each}
  {:else if forma === 'tarjetas'}{#each Array(filas) as _, i (i)}<div class="tarjeta"><b></b><span></span><span></span></div>{/each}
  {:else if forma === 'grafica'}<div class="eje"></div><div class="eje"></div><div class="eje"></div>
  {:else if forma === 'mapa'}<div class="plano"><i></i><i></i><i></i></div>
  {:else}{#each Array(filas) as _, i (i)}<span class:corta={i % 3 === 2}></span>{/each}{/if}
</div>

<style>
  .esqueleto { position: relative; overflow: hidden; padding: 0.75rem 0; animation: aparece 260ms var(--peso) 90ms backwards; }
  .esqueleto::after { content: ''; position: absolute; inset: 0; background: linear-gradient(100deg, transparent 30%, var(--velo) 46%, var(--velo) 54%, transparent 70%); transform: translateX(100%); animation: barre 1100ms var(--peso) 160ms backwards; }
  @keyframes barre { from { transform: translateX(-100%); } }
  span, b { display: block; height: 1px; background: linear-gradient(90deg, var(--filo-fuerte), transparent 85%); } b { height: 1.1rem; background: var(--fondo-2); }
  .lineas { display: grid; gap: 1.1rem; } .corta { width: 62%; }
  .renglon { display: grid; grid-template-columns: 2.6rem 2fr 1fr 1fr; align-items: center; gap: 1.2rem; padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .renglon b { height: 2.6rem; }
  .cifras { display: flex; flex-wrap: wrap; gap: 1.4rem 2.8rem; } .cifra { display: grid; gap: 0.7rem; width: 7rem; } .cifra b { height: 2.2rem; width: 80%; }
  .tarjetas { display: grid; grid-template-columns: repeat(auto-fit, minmax(15.5rem, 1fr)); gap: 1rem; } .tarjeta { display: grid; gap: 1.2rem; align-content: start; height: 13rem; padding: 1.3rem; border: 1px solid var(--filo); } .tarjeta b { width: 45%; }
  .grafica { display: grid; align-content: space-between; height: 12rem; margin-left: 3.4rem; } .eje { height: 1px; background: var(--filo); }
  .plano { display: grid; grid-template-columns: 1fr 2fr 1.4fr; gap: 1px; height: min(26rem, 40vw); border: 1px solid var(--filo); background: var(--filo); } .plano i { background: var(--fondo-1); }
</style>
