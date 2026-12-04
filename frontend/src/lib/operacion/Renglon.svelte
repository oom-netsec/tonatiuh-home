<script lang="ts">
  // Un renglón de una diferencia, lado a lado o, angosto, uno sobre otro. Lo distinto y lo hallado se ven a la vez.
  import { di } from '#lib/idioma/idioma.svelte';
  import { trozos, type Hallado } from './buscar';
  import { marcar, type Fila } from './comparar';
  let { f, i, hallado, angosto = false, aqui = false, actual = false }: { f: Fila; i?: number; hallado?: Hallado; angosto?: boolean; aqui?: boolean; actual?: boolean } = $props();
  const NADA: [number, number][] = [];
  const m = $derived(f.t === 'cambia' ? marcar(f.a ?? '', f.b ?? '') : null);
  const tramo = (x: [string, string, string] | undefined): [number, number] | null => (x && x[1] ? [x[0].length, x[0].length + x[1].length] : null);
  const SIGNO = { igual: '', cambia: '≠', quita: '−', agrega: '+' } as const;
  const DICHO = { igual: '', cambia: di('operacion.cambiada'), quita: di('operacion.quitada'), agrega: di('operacion.agregada') } as const;
</script>

{#snippet linea(texto: string | null, dif: [number, number] | null, hh: [number, number][])}{#each trozos(texto ?? '', dif, hh) as z, k (k)}{#if z.dif}<mark class:h={z.h}>{z.t}</mark>{:else if z.h}<span class="h">{z.t}</span>{:else}{z.t}{/if}{/each}{/snippet}

<div class="r {f.t}" class:angosto class:aqui class:actual data-i={i}>
  {#if f.t !== 'igual'}<span class="solo-lector">{DICHO[f.t]}:</span>{/if}
  <span class="n na">{f.na ?? ''}</span><code class="a">{@render linea(f.a, tramo(m?.[0]), hallado?.a ?? NADA)}</code>
  <span class="s" aria-hidden="true">{SIGNO[f.t]}</span>
  <span class="n nb">{f.nb ?? ''}</span><code class="b">{@render linea(f.b, tramo(m?.[1]), hallado?.b ?? NADA)}</code>
</div>

<style>
  .r { display: grid; grid-template-columns: 3.4rem minmax(0, 1fr) 1.6rem 3.4rem minmax(0, 1fr); content-visibility: auto; contain-intrinsic-size: auto 1.65em; }
  code { font: inherit; white-space: pre-wrap; overflow-wrap: anywhere; padding: 0 0.6rem; min-height: 1.65em; } .n { color: var(--t3); text-align: right; padding-right: 0.8rem; user-select: none; } .s { text-align: center; color: var(--t2); user-select: none; }
  .cambia code { background: #21170d; } .cambia mark { background: #7a4a1a; color: #fff3e2; } .quita .a { background: #2a1310; color: #ffd0c6; } .agrega .b { background: #12210f; color: #d3edcf; } .quita .b, .agrega .a { background: repeating-linear-gradient(135deg, #0f0f11 0 6px, #0b0b0d 6px 12px); }
  .cambia .s { color: var(--aviso); } .quita .s { color: var(--caido); } .agrega .s { color: var(--ok); }
  .actual { box-shadow: inset 3px 0 0 var(--metal), inset -3px 0 0 var(--metal); }
  /* lo hallado va con filo, no con fondo: el color de las diferencias se sigue viendo debajo */
  .h { box-shadow: inset 0 0 0 1px var(--metal), inset 0 -2px 0 var(--luz); color: var(--luz); border-radius: 1px; -webkit-box-decoration-break: clone; box-decoration-break: clone; } .aqui { background: var(--velo); } .aqui .h { box-shadow: inset 0 0 0 2px var(--luz); } .aqui .n { color: var(--luz); }
  .angosto { grid-template-columns: 2.8rem minmax(0, 1fr); } .angosto .s { display: none; } .igual.angosto .nb, .igual.angosto .b { display: none; }
  .quita.angosto .b, .agrega.angosto .a, .quita.angosto .nb, .agrega.angosto .na { display: none; }
  .cambia.angosto .a { background: #2a1310; } .cambia.angosto .b { background: #12210f; }
  /* angosto no hay columna de signo: va junto al número, para que no sea solo color */
  .quita.angosto .na::after, .cambia.angosto .na::after { content: ' −'; color: var(--caido); } .agrega.angosto .nb::after, .cambia.angosto .nb::after { content: ' +'; color: var(--ok); }
</style>
