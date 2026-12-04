<script lang="ts">
  // Toca el plano para poner el equipo; también se puede escribir en cm.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { casa, PISOS } from '#lib/casa/iso';
  import Plano from '#lib/casa/Plano.svelte';
  import { deCasa, enPlano, rumbo } from '#lib/casa/plano';
  let { lugar = $bindable(null), edita = true, nombre = di('equipos.equipo') }: { lugar?: E['Lugar'] | null; edita?: boolean; nombre?: string } = $props();
  const piso = $derived(lugar?.piso ?? (PISOS[0]?.id ?? ''));
  let ancho = $state(0);
  const q = $derived(lugar && enPlano(lugar));
  const red = (v: number, max: number) => Math.round(Math.max(0, Math.min(max, v)) / 5) * 5;
  function pon(c: Partial<E['Lugar']>) { lugar = { piso, x: 200, y: 400, angulo: null, etiqueta: null, ...lugar, ...c }; }
  function toca(e: MouseEvent) {
    if (!edita) return;
    const svg = (e.currentTarget as HTMLElement).querySelector('svg');
    const m = svg?.getScreenCTM()?.inverse();
    if (!m) return;
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(m);
    const c = deCasa(p.x, p.y);
    pon({ x: red(c.x, casa.ancho), y: red(c.y, casa.fondo) });
  }
</script>

<div class="fila pisos" role="group" aria-label={di('equipos.piso')}>{#each PISOS as p (p.id)}<button type="button" class="boton chico" aria-pressed={piso === p.id} disabled={!edita} onclick={() => pon({ piso: p.id })}>{p.titulo}</button>{/each}</div>
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="plano" class:edita onclick={toca} bind:clientWidth={ancho}>
  <Plano {piso} chica={ancho > 0 && ancho < 1000} ocupado={q ? [[q.x - 24, q.y - 24, q.x + 24, q.y + 24]] : []} etiqueta={di('equipos.planoLugar', { nombre })}>
    {#if lugar && q}
      {#if lugar.angulo != null}<path class="cono" transform="translate({q.x} {q.y}) rotate({rumbo(lugar.angulo)})" d="M0 0L150 -80A170 170 0 0 1 150 80Z" />{/if}
      <path class="aqui" d="M{q.x} {q.y - 20}l20 20-20 20-20-20z" />
    {/if}
  </Plano>
</div>
{#if edita}
  <div class="fila cm">
    <label class="etiqueta">{di('equipos.anchoCm')} <input class="campo" type="number" min="0" max={casa.ancho} value={lugar?.x ?? ''} onchange={(e) => pon({ x: red(+e.currentTarget.value, casa.ancho) })} /></label>
    <label class="etiqueta">{di('equipos.largoCm')} <input class="campo" type="number" min="0" max={casa.fondo} value={lugar?.y ?? ''} onchange={(e) => pon({ y: red(+e.currentTarget.value, casa.fondo) })} /></label>
    <label class="etiqueta">{di('equipos.rumbo')} <input class="campo" type="number" min="0" max="359" value={lugar?.angulo ?? ''} placeholder={di('equipos.aplica')} onchange={(e) => pon({ angulo: e.currentTarget.value === '' ? null : +e.currentTarget.value })} /></label>
    {#if lugar}<button type="button" class="boton chico plano-b" onclick={() => (lugar = null)}>{di('equipos.quitarPlano')}</button>{/if}
  </div>
{/if}

<style>
  .pisos { margin-bottom: 0.8rem; } .plano { border: 1px solid var(--filo); } .edita { cursor: crosshair; }
  .aqui { fill: var(--luz); stroke: #08080a; stroke-width: 5; } .cono { fill: var(--metal); opacity: 0.2; }
  .cm { margin-top: 1rem; align-items: flex-end; } .cm .etiqueta { width: 9rem; } .plano-b { border-color: transparent; }
</style>
