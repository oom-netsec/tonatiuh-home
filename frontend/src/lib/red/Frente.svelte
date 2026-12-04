<script lang="ts">
  // El frente del 3560: dos hileras, cada puerto se enciende con su tráfico real. Se enciende en orden al entrar.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { valor } from '#lib/idioma/valores';
  import { bps } from '#lib/formato';
  // `placa`: el nombre de otro switch; el principal sigue diciendo su modelo.
  let { puertos, elegido = $bindable(null), placa }: { puertos: E['Puerto'][]; elegido?: string | null; placa?: string } = $props();
  const cols = $derived(Math.ceil(puertos.length / 2));
  /** 0.35–1 según el tráfico, en escala logarítmica */
  const luz = (p: E['Puerto']) => (p.estado !== 'arriba' ? 0 : 0.35 + 0.65 * Math.min(1, Math.max(0, (Math.log10(Math.max(1e4, (p.entradaBps ?? 0) + (p.salidaBps ?? 0))) - 4) / 4)));
  const dicho = (p: E['Puerto']) => `${p.puerto.split('/').pop()} ${p.descripcion || (p.estado === 'apagado' ? di('comun.v_apagado') : di('comun.v_libre'))}, ${p.puerto}: ${p.estado === 'arriba' ? di('red.arribaMbSEntra', { mbps: p.mbps, entradaBps: bps(p.entradaBps), salidaBps: bps(p.salidaBps) }) : valor(p.estado)}${p.lento ? di('red.lento') : ''}${p.protegido ? di('red.protegidoMin') : ''}`;
</script>

<div class="chasis">
  <div class="placa" aria-hidden="true"><span>{placa ?? di('red.catalyst3560')}</span><i></i></div>
  <div class="puertos" style:--cols={cols}>
    {#each puertos as p, i (p.puerto)}
      <button class="puerto {p.estado}" class:lento={p.lento} class:elegido={elegido === p.puerto} aria-pressed={elegido === p.puerto} aria-label={dicho(p)} title={p.descripcion || p.puerto} onclick={() => (elegido = elegido === p.puerto ? null : p.puerto)}>
        <span class="num">{p.puerto.split('/').pop()}</span>
        <svg viewBox="0 0 44 36" aria-hidden="true">
          <path class="hueco" d={i % 2 ? 'M2 2h40v24h-8v4h-5v4H15v-4h-5v-4H2z' : 'M2 34h40V10h-8V6h-5V2H15v4h-5v4H2z'} />
          {#each [0, 1, 2, 3, 4, 5, 6, 7] as k (k)}<path class="pin" d="M{9 + k * 3.7} {i % 2 ? 3 : 33}v{i % 2 ? 7 : -7}" />{/each}
          {#if p.estado === 'arriba'}<path class="clavija" d={i % 2 ? 'M8 8h28v14h-6v4H14v-4H8z' : 'M8 28h28V14h-6v-4H14v4H8z'} />{/if}
          {#if p.estado === 'apagado'}<path class="tachado" d="M6 6l32 24M38 6 6 30" />{/if}
        </svg>
        <span class="leds"><i class="led" style:opacity={luz(p)} style:transition-delay="{i * 38}ms"></i>{#if p.poe?.watts}<i class="led poe"></i>{/if}</span>
        <span class="pie">{p.descripcion || (p.estado === 'apagado' ? di('comun.v_apagado') : di('comun.v_libre'))}</span>
      </button>
    {/each}
  </div>
</div>

<style>
  .chasis { position: relative; padding: 1.2rem clamp(1rem, 2.2vw, 2.4rem) 1.4rem; border: 1px solid #302b22; border-radius: var(--corte); corner-shape: bevel; background: linear-gradient(180deg, #232125, #131216 12%, #0f0e11 86%, #08080a); box-shadow: inset 0 1px 0 rgb(255 244 207 / 0.2), 0 26px 60px rgb(0 0 0 / 0.7); overflow-x: auto; }
  .placa { display: flex; align-items: center; gap: 1.2rem; margin-bottom: 1.1rem; font: 500 0.78rem var(--titulos); color: var(--hondo); letter-spacing: 0.12em; } .placa i { flex: 1; height: 1px; background: linear-gradient(90deg, var(--brasa), transparent); }
  .puertos { display: grid; grid-auto-flow: column; grid-template-rows: auto auto; grid-template-columns: repeat(var(--cols), minmax(4.4rem, 1fr)); gap: 0.9rem 0.5rem; }
  .puerto { display: grid; grid-template-columns: auto 1fr auto; grid-template-areas: 'num jack leds' 'pie pie pie'; align-items: center; gap: 0.25rem 0.4rem; padding: 0.45rem; border: 1px solid transparent; border-radius: 2px; background: none; cursor: pointer; min-width: 0; }
  .puerto:hover { border-color: var(--filo-fuerte); } .elegido { border-color: var(--metal); background: var(--velo); }
  .num { grid-area: num; font: 500 0.78rem var(--titulos); color: var(--t3); width: 1.2rem; text-align: right; }
  svg { grid-area: jack; width: 100%; max-width: 3.1rem; justify-self: center; }
  .hueco { fill: #050506; stroke: #3a352b; stroke-width: 1.4; } .pin { stroke: var(--brasa); stroke-width: 1.5; }
  .clavija { fill: #24211d; stroke: var(--hondo); stroke-width: 1.3; } .tachado { stroke: var(--t3); stroke-width: 1.6; }
  .leds { grid-area: leds; display: grid; gap: 0.35rem; width: 0.55rem; }
  .led { display: block; width: 0.5rem; height: 0.5rem; background: var(--luz); box-shadow: 0 0 10px 1px var(--metal); transition: opacity 600ms var(--peso); animation: enciende 380ms var(--peso) backwards; }
  .led.poe { background: #8fa3b8; box-shadow: none; opacity: 0.85; } .lento .led:not(.poe) { background: var(--aviso); box-shadow: 0 0 10px 1px var(--aviso); }
  @keyframes enciende { from { opacity: 0; } }
  .puerto:nth-child(n + 3) .led { animation-delay: 40ms; } .puerto:nth-child(n + 5) .led { animation-delay: 80ms; } .puerto:nth-child(n + 7) .led { animation-delay: 120ms; } .puerto:nth-child(n + 9) .led { animation-delay: 160ms; } .puerto:nth-child(n + 11) .led { animation-delay: 200ms; } .puerto:nth-child(n + 13) .led { animation-delay: 240ms; } .puerto:nth-child(n + 15) .led { animation-delay: 280ms; }
  .pie { grid-area: pie; font-size: 0.74rem; color: var(--t2); text-align: center; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .puerto:not(.arriba) .pie { color: var(--t3); }
  @media (max-width: 700px) { .puertos { grid-auto-flow: row; grid-template-rows: none; grid-template-columns: repeat(4, 1fr); } .num { width: auto; } .chasis { padding-inline: 0.5rem; } .puerto { padding: 0.35rem 0.1rem; } }
</style>
