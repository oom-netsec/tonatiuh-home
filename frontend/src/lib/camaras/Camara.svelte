<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { casa, PISOS } from '#lib/casa/iso';
  import { hace } from '#lib/formato';
  import Estado from '#lib/componentes/Estado.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { untrack } from 'svelte';
  import type { Turnos } from './turnos.svelte';
  import { ver, type Estado as Video } from './video';
  let { c, enVivo, grande = false, llena = false, alTocar, dice, turnos }: { c: E['Camara']; enVivo: boolean; grande?: boolean; /** ocupa toda su pieza */ llena?: boolean; alTocar?: () => void; dice?: string; /** tope de video a la vez */ turnos?: Turnos } = $props();
  let v = $state<HTMLVideoElement>(), caja = $state<HTMLElement>(), visible = $state(false), oculta = $state(document.hidden), e = $state<'quieta' | Video>('quieta'), mensaje = $state(''), intento = $state(0);
  const turno = Symbol('video');
  const estado = $derived(vivo.estados.get(c.equipo) ?? c.estado);
  const quiere = $derived(enVivo && visible && !oculta), conectar = $derived(quiere && (!turnos || turnos.puede(turno)));
  $effect(() => { if (!turnos || !quiere) return; const t = turnos; untrack(() => t.pedir(turno)); return () => t.soltar(turno); });
  $effect(() => { if (!caja) return; const o = new IntersectionObserver((x) => { visible = !!x[0]?.isIntersecting; }); o.observe(caja); return () => o.disconnect(); });
  $effect(() => { const f = () => (oculta = document.hidden); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  $effect(() => { void intento; if (!conectar || !v) return; const fin = ver(c.id, v, (x, m = '') => { e = x; mensaje = m; }); return () => { fin(); e = 'quieta'; }; });
  const piso = $derived(casa.pisos.find((p) => p.id === c.lugar?.piso));
</script>

<div class="camara" class:grande class:llena bind:this={caja}>
  <div class="cuadro">
    {#if piso && c.lugar}
      <svg viewBox="{c.lugar.y - 360} {c.lugar.x - 225} 800 450" preserveAspectRatio="xMidYMid slice" aria-hidden="true" class="plano">
        <rect x="0" y="0" width={casa.fondo} height={casa.ancho} />
        {#each piso.muros as m, i (i)}<line class:ext={m.ext} x1={m.a[1]} y1={m.a[0]} x2={m.b[1]} y2={m.b[0]} />{/each}
        {#if c.lugar.angulo != null}<path class="cono" transform="translate({c.lugar.y} {c.lugar.x}) rotate({90 - c.lugar.angulo})" d="M0 0L230 -125A262 262 0 0 1 230 125Z" />{/if}<path class="aqui" d="M{c.lugar.y} {c.lugar.x - 18}l18 18-18 18-18-18z" />
      </svg>
    {/if}
    <video bind:this={v} class:si={e === 'vivo'} muted autoplay playsinline aria-label={di('camaras.video', { nombre: c.nombre })}></video>
    {#if turnos?.espera(turno)}<p class="dice" role="status"><Icono n="reloj" t={20} /><span>{di('camaras.esperaTurno', { n: turnos.tope })}</span></p>{:else if e === 'conectando'}<p class="dice"><span>{di('camaras.pidiendoVideo')}</span></p>{:else if e === 'sin_video' || e === 'cortado'}<p class="dice" role="status"><Icono n="aviso" t={20} /><span>{e === 'cortado' ? di('camaras.cortoVideo') : ''}{mensaje || (e === 'cortado' ? di('camaras.volviendoPedirlo') : di('camaras.llegoVideoSigueIntentando'))}</span><button class="boton chico" onclick={() => intento++}>{di('camaras.reintentar')}</button></p>{/if}
    {#if alTocar}<button class="toca" aria-label={dice ?? di('camaras.verGrande', { nombre: c.nombre })} onclick={alTocar}></button>{/if}
  </div>
  <div class="pie"><b>{c.nombre}</b><span class="tenue">{PISOS.find((p) => p.id === c.lugar?.piso)?.titulo ?? ''}</span><span class="est"><Estado e={estado} /></span>{#if estado !== 'ok' && c.ultimaImagen}<span class="tenue">{di('camaras.ultimaImagen', { ultimaImagen: hace(c.ultimaImagen) })}</span>{/if}</div>
</div>

<style>
  .camara { display: grid; align-content: start; gap: 0.7rem; min-width: 0; } .cuadro { position: relative; aspect-ratio: 16 / 9; border: 1px solid var(--filo-fuerte); background: radial-gradient(ellipse at 50% 40%, #131215, #060607 75%); overflow: hidden; }
  .cuadro:hover { border-color: var(--hondo); }
  .plano { position: absolute; inset: 0; width: 100%; height: 100%; } rect { fill: #0d0c0e; stroke: #2d2a26; stroke-width: 2; } line { stroke: #2d2a26; stroke-width: 3; } line.ext { stroke: var(--brasa); stroke-width: 4; } .cono { fill: var(--metal); opacity: 0.16; } .aqui { fill: var(--luz); }
  video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity 500ms var(--peso); } video.si { opacity: 1; } .grande video { object-fit: contain; background: #000; }
  .dice { position: absolute; inset: auto 0 0; display: flex; align-items: center; gap: 0.6rem; margin: 0; padding: 0.5rem 0.9rem; min-height: 2.8rem; background: #08080a; font-size: 0.85rem; color: var(--t2); z-index: 1; pointer-events: none; } .dice .boton { pointer-events: auto; margin-left: auto; position: relative; z-index: 2; }
  .toca { position: absolute; inset: 0; border: 0; background: none; cursor: zoom-in; } .toca:focus-visible { outline-offset: -4px; }
  .pie { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.1rem 1rem; font-size: 0.85rem; } .pie b { font: 400 1.08rem var(--titulos); } .est { margin-left: auto; }
  .llena { height: 100%; grid-template-rows: minmax(0, 1fr) auto; align-content: stretch; gap: 0.3rem; } .llena .cuadro { aspect-ratio: auto; min-height: 0; }
  .grande { height: 100%; align-content: stretch; grid-template-rows: 1fr auto; } .grande .cuadro { aspect-ratio: auto; border: 0; }
</style>
