<script lang="ts">
  // La historia de algo en la red: la de un equipo o la de una MAC sin alta.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { duracion, fechaCorta, num } from '#lib/formato';
  import Numero from '#lib/componentes/Numero.svelte';
  let { x }: { x: E['Expediente'] | E['ExpedienteMac'] } = $props();
  const partes = (m: Record<string, number>) => { const t = Object.values(m).reduce((a, b) => a + b, 0) || 1; return Object.entries(m).sort((a, b) => b[1] - a[1]).map(([k, v]) => ({ k, v, f: v / t })); };
  const mx = $derived(Math.max(1, ...x.porHora));
</script>

<dl class="cifras">
  <div><dt>{di('equipos.conectado2')}</dt><dd><Numero v={x.minutos / 60} u="h" metal /></dd></div>
  <div><dt>{di('equipos.saltos')}</dt><dd><Numero v={x.saltos} /></dd></div>
  <div><dt>{di('equipos.salidas')}</dt><dd><Numero v={x.salidas} /></dd></div>
  {#if x.senal}<div><dt>{di('equipos.senal')}</dt><dd><Numero v={x.senal.prom} u="dBm" /></dd></div>{/if}
</dl>
<h3>{di('equipos.horasEsta')}</h3>
<div class="horas" role="img" aria-label={di('equipos.minutosConectadoHoraDia')}>{#each x.porHora as v, h (h)}<span title="{h}:00, {num(v)}"><i data-crece="y" style:transform="scaleY({Math.max(0.01, v / mx)})"></i>{#if h % 6 === 0}<small>{h}</small>{/if}</span>{/each}</div>
<div class="dosp">
  {#each [[di('equipos.punto'), x.porAp], [di('equipos.banda'), x.porBanda]] as [t, m] (t)}
    <div><h3>{t}</h3>{#each partes(m as Record<string, number>) as p (p.k)}<div class="parte"><span>{p.k}</span><span class="nums tenue">{duracion(p.v)}</span><i class="raya"><b data-crece="x" style:transform="scaleX({p.f})"></b></i></div>{:else}<p class="tenue">{di('equipos.sinWiFi')}</p>{/each}</div>
  {/each}
</div>
<p class="tenue pie">{x.primera ? di('equipos.primeraVez', { primera: fechaCorta(x.primera) }) : ''}{x.ssids.length ? di('equipos.red', { v1: x.ssids.join(', ') }) : ''}{x.ips.length ? di('equipos.haUsado', { v1: x.ips.join(', ') }) : ''}{x.puertos.length ? di('equipos.puertos', { v1: x.puertos.join(', ') }) : ''}</p>

<style>
  h3 { margin-bottom: 0.4rem; } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; }
  .cifras { display: flex; flex-wrap: wrap; gap: 1rem 2.6rem; align-items: flex-end; margin: 0 0 1.6rem; } .cifras dd { display: flex; font-size: 1.7rem; line-height: 1.2; } .cifras div:first-child dd { font-size: 2.9rem; font-weight: 300; line-height: 1.1; }
  .horas { display: grid; grid-template-columns: repeat(24, 1fr); gap: 3px; height: 6rem; margin: 0.8rem 0 2.4rem; } .horas span { position: relative; border-bottom: 1px solid var(--filo-fuerte); } .horas i { display: block; height: 100%; background: linear-gradient(180deg, var(--metal), var(--hondo)); transform-origin: bottom; } .horas small { position: absolute; top: calc(100% + 0.25rem); font-size: 0.72rem; color: var(--t3); }
  .dosp { display: grid; grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr)); gap: 1.4rem 2.4rem; } h3 { margin-bottom: 0.4rem; }
  .parte { display: flex; justify-content: space-between; flex-wrap: wrap; padding: 0.4rem 0; font-size: 0.9rem; } .raya { width: 100%; height: 3px; margin-top: 0.3rem; background: var(--filo); overflow: hidden; } .raya b { display: block; height: 100%; background: var(--metal); transform-origin: left; }
  .pie { margin-top: 1.2rem; }
</style>
