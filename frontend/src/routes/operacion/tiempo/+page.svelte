<script lang="ts">
  // Máquina del tiempo: la barra mueve el frente del switch, el plano, los clientes y las cifras a la vez.
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarSwitch } from '#lib/estado/lecturas';
  import { bps, fecha, fechas, momento, sumar, tasa } from '#lib/formato';
  import { PISOS } from '#lib/casa/iso';
  import { valor } from '#lib/idioma/valores';
  import Anillos from '#lib/casa/Anillos.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Senal from '#lib/componentes/Senal.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Frente from '#lib/red/Frente.svelte';

  const SEMANA = 7 * 864e5, PASO = 6e5;
  const ahora = Date.now();
  const inicial = new Date(page.url.searchParams.get('t') ?? ahora).getTime();
  let t = $state(Math.max(ahora - SEMANA, Math.min(ahora, Number.isNaN(inicial) ? ahora : inicial)));
  let foto = $state.raw<E['Foto'] | null>(null), error = $state(''), piso = $state((PISOS[0]?.id ?? '')), elegido = $state<string | null>(null);
  const sw = usarSwitch(), eq = usarEquipos();
  const mapa = usar('mapa', () => pedir(api.GET('/red/wifi/mapa')), 'wifi');
  const inc = usar('incidentes:7', () => pedir(api.GET('/operacion/incidentes', { params: { query: { dias: 7 } } })));
  let turno = 0, espera: ReturnType<typeof setTimeout>;
  $effect(() => {
    const cuando = new Date(t).toISOString(), mio = ++turno;
    clearTimeout(espera);
    espera = setTimeout(async () => {
      try { const f = await pedir(api.GET('/operacion/foto', { params: { query: { cuando } } })); if (mio === turno) { foto = f; error = ''; } } catch (x) { if (mio === turno) { foto = null; error = x instanceof Falla ? x.message : di('operacion.algoFallo'); } } // la de antes no es de esta fecha
    }, 140);
  });
  const ir = (d: number) => (t = Math.max(ahora - SEMANA, Math.min(ahora, t + d)));
  /** Puertos de ese momento con la forma del frente; lo que la foto no guarda queda vacío, no inventado. */
  const puertos = $derived((foto?.puertos ?? []).map((p): E['Puerto'] => ({ ...(sw.datos?.puertos.find((x) => x.puerto === p.puerto) ?? {} as E['Puerto']), puerto: p.puerto, descripcion: p.descripcion, estado: p.estado as E['Puerto']['estado'], mbps: p.mbps, entradaBps: p.entradaBps, salidaBps: p.salidaBps, poe: null, lento: false, errores: null, descartes: null })));
  const total = $derived(tasa(sumar(puertos.map((p) => p.entradaBps))));
  const x = (c: string | number) => ((new Date(c).getTime() - (ahora - SEMANA)) / SEMANA) * 100;
  const dias = Array.from({ length: 8 }, (_, i) => { const d = new Date(ahora - SEMANA + i * 864e5); d.setHours(0, 0, 0, 0); return d.getTime(); }).filter((d) => d > ahora - SEMANA && d < ahora);
  const diaN = fechas({ weekday: 'short', day: 'numeric' });
</script>

<Titulo titulo={di('operacion.tiempo')} />
<div class="reloj">
  <p class="cuando" aria-live="polite">{fecha(t)}{#if ahora - t < PASO}<span class="chip">{di('operacion.ahora')}</span>{/if}</p>
  <dl><div><dt>{di('operacion.clientes2')}</dt><dd><Numero v={foto?.cuandoWifi ? foto.clientes.length : null} metal /></dd></div><div><dt>{di('operacion.puertosArriba')}</dt><dd><Numero v={foto ? puertos.filter((p) => p.estado === 'arriba').length : null} metal /></dd></div><div><dt>{di('operacion.pasando')}</dt><dd><Numero v={total.v} d={total.d} u={total.u} metal /></dd></div></dl>
</div>
<div class="barra">
  <div class="riel" aria-hidden="true">
    {#each inc.datos ?? [] as i (i.id)}<button tabindex="-1" class="inc" style:left="{x(i.inicio)}%" style:width="max(3px, {Math.max(0, x(i.fin ?? ahora) - x(i.inicio))}%)" title="{i.titulo}, {momento(i.inicio)}" onclick={() => (t = new Date(i.inicio).getTime() + 6e4)}></button>{/each}
    {#each dias as d (d)}<span class="dia" style:left="{x(d)}%">{x(d) < 93 ? diaN.format(d).replace('.', '') : ''}</span>{/each}
  </div>
  <input type="range" min={ahora - SEMANA} max={ahora} step={6e4} bind:value={t} aria-label={di('operacion.momento')} aria-valuetext={fecha(t)} />
  <div class="fila saltos">
    {#each [[-864e5, di('operacion.n1Dia')], [-36e5, '−1 h'], [-PASO, '−10 min'], [-6e4, '−1 min'], [6e4, '+1 min'], [PASO, '+10 min'], [36e5, '+1 h'], [864e5, di('operacion.n1Dia2')]] as [d, n] (n)}<button class="boton chico" onclick={() => ir(d as number)}>{n}</button>{/each}
    <button class="boton chico" onclick={() => (t = ahora)}>{di('operacion.ahora')}</button>
    {#if error}<span class="t-aviso fila"><Icono n="aviso" t={16} /> {error}</span>{/if}
    {#if foto}<span class="tenue">{foto.cuandoWifi ? di('operacion.wiFi', { cuandoWifi: momento(foto.cuandoWifi) }) : di('operacion.hayDatosWiFi')}</span>{/if}
  </div>
  {#if inc.datos?.length}<div class="fila saltos" role="group" aria-label={di('operacion.incidentes')}>{#each inc.datos as i (i.id)}<button class="boton chico plano" onclick={() => (t = new Date(i.inicio).getTime() + 6e4)}><Icono n="aviso" t={14} /> {i.titulo}, {momento(i.inicio)}</button>{/each}</div>{/if}<!-- el riel es dibujo: aquí se llega a cada incidente con teclado y lector -->
</div>

{#if foto}
  <Frente {puertos} bind:elegido />
  {#if elegido}{@const p = puertos.find((y) => y.puerto === elegido)}{#if p}<p class="fila pto"><b>{p.puerto}</b><span>{p.descripcion}</span><span class="tenue">{di('operacion.entraSale', { estado: valor(p.estado), entradaBps: bps(p.entradaBps), salidaBps: bps(p.salidaBps) })}</span></p>{/if}{/if}
  <div class="dos">
    <section>
      <div class="fila pisos" role="group" aria-label={di('operacion.piso')}>{#each PISOS as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => (piso = p.id)}>{p.titulo}</button>{/each}</div>
      <Anillos {piso} aps={mapa.datos?.aps ?? []} anillos={foto.anillos} equipos={eq.datos ?? []} />
    </section>
    <section>
      {#if foto.cuandoWifi}<h2>{di('operacion.clientes3', { n: foto.clientes.length })}</h2>
      <ul>{#each foto.clientes as c (c.mac)}<li><span class="crece">{c.nombre ?? c.mac}</span><span class="tenue">{c.ap}</span><Senal rssi={c.rssi} calidad={c.calidad} /></li>{:else}<li class="tenue">{di('operacion.nadie')}</li>{/each}</ul>
      {:else}<h2>{di('operacion.clientes2')}</h2><p class="tenue">{di('operacion.hayDatosWiFi')}</p>{/if}
    </section>
  </div>
{:else if !error}<p class="vacio">{di('operacion.leyendoEseMomento')}</p>{/if}

<style>
  .reloj { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end; gap: 1rem 3rem; margin-bottom: 1.6rem; } .cuando { display: flex; align-items: center; gap: 1rem; margin: 0; font: 300 clamp(1.6rem, 2.6vw, 2.6rem) var(--titulos); }
  dl { display: flex; gap: 2.4rem; margin: 0; } dt { font-size: 0.83rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 2.1rem; line-height: 1.15; font-weight: 300; }
  .barra { margin-bottom: 2.4rem; } .riel { position: relative; height: 2.4rem; border-bottom: 1px solid var(--filo-fuerte); } .inc { position: absolute; bottom: 0; height: 1rem; padding: 0; border: 0; background: var(--caido); cursor: pointer; } .dia { position: absolute; top: 0; padding-left: 0.4rem; border-left: 1px solid var(--filo-fuerte); font-size: 0.75rem; color: var(--t3); white-space: nowrap; height: 100%; }
  input { display: block; width: 100%; height: 2.75rem; margin: -0.6rem 0 0.6rem; appearance: none; background: none; cursor: grab; }
  input::-webkit-slider-runnable-track { height: 1px; background: var(--metal-filo); } input::-moz-range-track { height: 1px; background: var(--metal-filo); }
  input::-webkit-slider-thumb { appearance: none; width: 1.3rem; height: 1.3rem; margin-top: -0.65rem; rotate: 45deg; background: linear-gradient(135deg, var(--luz), var(--metal) 45%, var(--hondo)); border: 0; box-shadow: 0 0 0 4px var(--fondo), 0 0 0 5px var(--hondo); }
  input::-moz-range-thumb { width: 1.3rem; height: 1.3rem; border: 0; border-radius: 0; rotate: 45deg; background: linear-gradient(135deg, var(--luz), var(--metal) 45%, var(--hondo)); }
  .saltos { gap: 0.45rem; } .saltos .tenue { font-size: 0.85rem; margin-left: 0.6rem; }
  .dos { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: 2rem clamp(2rem, 4vw, 4.5rem); margin-top: 2.4rem; } .pisos { margin-bottom: 1rem; } li { display: flex; align-items: center; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } h2 { margin-bottom: 0.5rem; } .pto { margin: 1.2rem 0 0; }
  @media (max-width: 980px) { .dos { grid-template-columns: minmax(0, 1fr); } .dia:nth-of-type(odd) { font-size: 0; } }
</style>
