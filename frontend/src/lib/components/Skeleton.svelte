<script lang="ts">
  // Lo que va a llegar, con su forma. Una luz lo recorre una sola vez: si tarda más, se queda quieto.
  import { tr } from '#lib/language/language.svelte';
  let { shape = 'lines', rows = 4 }: { shape?: 'lines' | 'table' | 'figures' | 'cards' | 'chart' | 'map'; rows?: number } = $props();
</script>

<div class="skeleton {shape}" aria-busy="true" aria-label={tr('common.loading')} data-still>
  {#if shape === 'table'}{#each Array(rows) as _, i (i)}<div class="line"><b></b><span></span><span></span><span></span></div>{/each}
  {:else if shape === 'figures'}{#each Array(4) as _, i (i)}<div class="number"><span></span><b></b></div>{/each}
  {:else if shape === 'cards'}{#each Array(rows) as _, i (i)}<div class="card"><b></b><span></span><span></span></div>{/each}
  {:else if shape === 'chart'}<div class="axis"></div><div class="axis"></div><div class="axis"></div>
  {:else if shape === 'map'}<div class="floorPlan"><i></i><i></i><i></i></div>
  {:else}{#each Array(rows) as _, i (i)}<span class:cuts={i % 3 === 2}></span>{/each}{/if}
</div>

<style>
  .skeleton { position: relative; overflow: hidden; padding: 0.75rem 0; animation: aparece 260ms var(--peso) 90ms backwards; }
  .skeleton::after { content: ''; position: absolute; inset: 0; background: linear-gradient(100deg, transparent 30%, var(--velo) 46%, var(--velo) 54%, transparent 70%); transform: translateX(100%); animation: barre 1100ms var(--peso) 160ms backwards; }
  @keyframes barre { from { transform: translateX(-100%); } }
  span, b { display: block; height: 1px; background: linear-gradient(90deg, var(--filo-fuerte), transparent 85%); } b { height: 1.1rem; background: var(--fondo-2); }
  .lines { display: grid; gap: 1.1rem; } .cuts { width: 62%; }
  .line { display: grid; grid-template-columns: 2.6rem 2fr 1fr 1fr; align-items: center; gap: 1.2rem; padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .line b { height: 2.6rem; }
  .figures { display: flex; flex-wrap: wrap; gap: 1.4rem 2.8rem; } .number { display: grid; gap: 0.7rem; width: 7rem; } .number b { height: 2.2rem; width: 80%; }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(15.5rem, 1fr)); gap: 1rem; } .card { display: grid; gap: 1.2rem; align-content: start; height: 13rem; padding: 1.3rem; border: 1px solid var(--filo); } .card b { width: 45%; }
  .chart { display: grid; align-content: space-between; height: 12rem; margin-left: 3.4rem; } .axis { height: 1px; background: var(--filo); }
  .floorPlan { display: grid; grid-template-columns: 1fr 2fr 1.4fr; gap: 1px; height: min(26rem, 40vw); border: 1px solid var(--filo); background: var(--filo); } .floorPlan i { background: var(--fondo-1); }
</style>
