<script lang="ts">
  // Mapa de distancia: lo usan Red y la máquina del tiempo.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import Plano from './Plano.svelte';
  import { aPlano, cuartosDe, enPlano, nombres } from './plano';
  let { piso, aps, anillos, equipos }: { piso: string; aps: { ap: string; lugar: E['Lugar'] }[]; anillos: E['Anillo'][]; equipos: E['Equipo'][] } = $props();
  const aqui = $derived(aps.filter((a) => a.lugar.piso === piso).map((a) => ({ ...a, p: enPlano(a.lugar) })));
  let ancho = $state(0);
  const chica = $derived(ancho > 0 && ancho < 1000), k = $derived(chica ? 1.35 : 1);
  const puntosAp = $derived([...aqui.map((a) => [a.p.x - 46 * k, a.p.y - 46 * k, a.p.x + 46 * k, a.p.y + 18]), ...anillos.flatMap((x) => { const l = x.realCm != null && aqui.some((a) => a.ap === x.ap) ? equipos.find((e) => e.id === x.equipo)?.lugar : null; if (!l || l.piso !== piso) return []; const q = enPlano(l); return [[q.x - 13, q.y - 13, q.x + 13, q.y + 13]]; })]);
  // Un rumbo por equipo con el ángulo áureo, saltando lo que se encimaría con otro nombre.
  const puestos = $derived.by(() => {
    const cajas = [...nombres(cuartosDe(piso), puntosAp, chica).map((n) => n.caja), ...puntosAp];
    return anillos.flatMap((x, i) => {
      const a = aqui.find((y) => y.ap === x.ap);
      if (!a) return [];
      const e = equipos.find((y) => y.id === x.equipo), nombre = e?.nombre ?? x.mac.slice(-8), w = nombre.length * 11.5 * k + 26, h = 16 * k;
      let mejor = { x: 0, y: 0, c: Infinity, izq: false };
      for (let n = 0; n < 180; n++) {
        const izq = n % 2 === 1, g = (i + (n >> 1)) * 2.39996, q = { x: a.p.x + x.dCm * Math.cos(g), y: a.p.y + x.dCm * Math.sin(g) };
        const caja = izq ? [q.x - w, q.y - h, q.x + 14, q.y + h] : [q.x - 14, q.y - h, q.x + w, q.y + h];
        const fuera = caja[0]! < 4 || caja[2]! > 1596 || caja[1]! < 4 || caja[3]! > 451 ? 3 : 0;
        const c = cajas.filter((p) => caja[0]! < p[2]! && caja[2]! > p[0]! && caja[1]! < p[3]! && caja[3]! > p[1]!).length + fuera;
        if (c < mejor.c) mejor = { ...q, c, izq };
        if (!c) break;
      }
      mejor.x = Math.max(mejor.izq ? w + 8 : 20, Math.min(mejor.izq ? 1580 : 1584 - w, mejor.x)); // si la señal lo pone fuera de la casa, se queda en la orilla
      mejor.y = Math.max(24, Math.min(431, mejor.y));
      cajas.push(mejor.izq ? [mejor.x - w, mejor.y - h, mejor.x + 14, mejor.y + h] : [mejor.x - 14, mejor.y - h, mejor.x + w, mejor.y + h]);
      return [{ ...x, a, nombre, px: mejor.x, py: mejor.y, izq: mejor.izq, real: e?.lugar?.piso === piso && x.realCm != null ? aPlano(e.lugar.x, e.lugar.y) : null }];
    });
  });
</script>

<div class="caja" class:chica bind:clientWidth={ancho}>
<Plano {piso} {chica} ocupado={puntosAp} etiqueta={di('casa.distanciaEstimadaEquiposSus', { n: puestos.length })}>
  {#each puestos as x (x.mac)}<circle class="rango" cx={x.a.p.x} cy={x.a.p.y} r={(x.dMinCm + x.dMaxCm) / 2} stroke-width={Math.max(8, x.dMaxCm - x.dMinCm)} /><circle class="anillo" cx={x.a.p.x} cy={x.a.p.y} r={x.dCm} />{/each}
  {#each puestos as x (x.mac)}{#if x.real}<path class="real" d="M{x.real[0]} {x.real[1] - 11}l11 11-11 11-11-11z" />{/if}{/each}
  {#each puestos as x (x.mac)}<circle class="cliente" cx={x.px} cy={x.py} r="7" /><text class="rot" class:izq={x.izq} x={x.px + (x.izq ? -14 : 14)} y={x.py + 7}>{x.nombre}</text>{/each}
  {#each aqui as a, ai (ai)}<circle class="ap" cx={a.p.x} cy={a.p.y} r="15" /><text class="rot ap-t" x={a.p.x} y={a.p.y - 24}>{a.ap}</text>{/each}
</Plano>
</div>

<style>
  .caja { overflow-x: auto; } @media (max-width: 700px) { .caja :global(.hoja) { width: 54rem; } }
  .rango { fill: none; stroke: var(--metal); opacity: 0.02; } .anillo { fill: none; stroke: var(--metal); stroke-width: 1.6; opacity: 0.3; } .cliente { fill: var(--luz); } .real { fill: none; stroke: var(--t2); stroke-width: 2.4; }
  .ap { fill: #0b0b0e; stroke: var(--metal); stroke-width: 4; } .rot { fill: var(--t1); font: 500 20px var(--texto-f); paint-order: stroke; stroke: #0c0c0f; stroke-width: 5px; } .chica .rot { font-size: 27px; } .izq { text-anchor: end; } .ap-t { text-anchor: middle; fill: var(--luz); font-family: var(--titulos); }
</style>
