<script lang="ts">
  // Cada piso con sus equipos y el halo de cada punto de acceso según su calidad. Tocar las cifras de un punto filtra la lista.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { ESTADO } from '#lib/formato';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { ICONOS } from '#lib/componentes/iconos';
  import { PISOS } from './iso';
  import Plano from './Plano.svelte';
  import { cuartosDe, enPlano, escaleraDe, nombres } from './plano';
  let { aps, equipos, ap = $bindable('') }: { aps: E['Ap'][]; equipos: E['Equipo'][]; ap?: string } = $props();
  const estadoDe = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado;
  const puestos = $derived(equipos.filter((e) => e.lugar && e.etapa !== 'retirado'));
  const deAp = $derived(new Map(aps.flatMap((a) => (a.equipo ? [[a.equipo, a] as const] : []))));
  const conAp = (p: string) => puestos.some((e) => e.lugar!.piso === p && deAp.has(e.id));
  let elegido = $state<string | null>(null);
  const piso = $derived(elegido ?? PISOS.find((p) => conAp(p.id))?.id ?? (PISOS[0]?.id ?? ''));
  const aqui = $derived(puestos.filter((e) => e.lugar!.piso === piso));
  const sitio = $derived(new Map(aqui.map((e) => [e.id, enPlano(e.lugar!)])));
  const texto = (a: E['Ap']) => [`${a.nombre}: `, a.senalPromedio == null ? di('casa.clientes', { n: a.clientes }) : di('casa.clientesSenal', { n: a.clientes, senal: a.senalPromedio })] as const;
  // En un dibujo chico (iPad, teléfono) todo lo que se lee o se toca va más grande.
  let ancho = $state(0);
  const chica = $derived(ancho > 0 && ancho < 1000), k = $derived(chica ? 1.5 : 1);
  const iconos = $derived(aqui.map((e) => { const q = sitio.get(e.id)!; return [q.x - 18 * k, q.y - 24 * k, q.x + 22 * k, q.y + 18 * k]; }));
  /** En chico caben las cifras, no las palabras; el lector sí oye las dos. */
  const visto = (a: E['Ap']) => (chica ? `${a.clientes}${a.senalPromedio == null ? '' : ` · ${a.senalPromedio} dBm`}` : texto(a)[1]);
  // Las cifras de un punto de acceso se ven siempre: si cerca no hay hueco, el más próximo.
  const LEJOS = Array.from({ length: 21 * 21 }, (_, n): [number, number] => [((n % 21) - 10) * 40, (Math.floor(n / 21) - 10) * 22]).sort((p, q) => Math.hypot(...p) - Math.hypot(...q));
  // Cada letrero busca lugar: abajo, arriba, a un lado; ni sobre otro letrero ni sobre un icono. Los puntos de acceso escogen primero.
  const peso = (e: E['Equipo']) => (deAp.has(e.id) ? 2 : ['caido', 'aviso'].includes(estadoDe(e)) ? 1 : 0);
  type Puesto = { x: number; y: number; w: number; h: number; callado?: boolean };
  const letreros = $derived.by(() => {
    const cajas: number[][] = [...nombres(cuartosDe(piso), iconos, chica).map((n) => n.caja), ...iconos, ...(escaleraDe(piso, chica) ? [escaleraDe(piso, chica)!.caja] : [])];
    const r = new Map<string, Puesto>();
    for (const e of [...aqui].sort((a, b) => peso(b) - peso(a))) {
      const a = deAp.get(e.id), w = (a ? Math.max(visto(a).length, a.nombre.length + 1) * 8.6 + 20 : e.nombre.length * 8.9 + 8) * k, h = (a ? 46 : 20) * k, m = 22 * k, s = 28 * k, { x: cx, y: cy } = sitio.get(e.id)!;
      let mejor: Puesto = { x: cx, y: cy + 22 + h / 2, w, h }, peor = Infinity;
      for (const [dx, dy] of [...([[0, m + h / 2], [0, -s - h / 2], [m + 2 + w / 2, 0], [-m - 2 - w / 2, 0], [w / 2.4, m + h / 2], [-w / 2.4, m + h / 2], [w / 2.4, -s - h / 2], [-w / 2.4, -s - h / 2], [0, 2 * m + h / 2], [0, -2 * m - 6 - h / 2], [2 * m + w / 2, 26], [-2 * m - w / 2, 26], [0, 3 * m + h / 2], [0, -3 * m - h / 2], [w / 2, 3 * m + h / 2], [-w / 2, 3 * m + h / 2], [w / 2, -3 * m - h / 2], [-w / 2, -3 * m - h / 2], [-5 * m - w / 2, 0], [-5 * m - w / 2, -2 * m], [5 * m + w / 2, 0], [-7 * m - w / 2, 0], [-7 * m - w / 2, 2 * m]] as [number, number][]).slice(0, a ? undefined : 8), ...(a ? LEJOS : [])]) {
        const x = Math.max(w / 2 + 8, Math.min(1592 - w / 2, cx + dx)), y = Math.max(h / 2 + 8, Math.min(447 - h / 2, cy + dy)), c = [x - w / 2, y - h / 2, x + w / 2, y + h / 2];
        const encima = cajas.reduce((s, b) => s + Math.max(0, Math.min(c[2]!, b[2]!) - Math.max(c[0]!, b[0]!)) * Math.max(0, Math.min(c[3]!, b[3]!) - Math.max(c[1]!, b[1]!)), 0);
        if (encima < peor) { peor = encima; mejor = { x, y, w, h }; }
        if (!encima) break;
      }
      // Un nombre que se encimaría se calla: queda al pasar o enfocar su marca. Lo que pide atención y los puntos de acceso se ven siempre.
      if (!a && peor > 60 && peor < Infinity && !['caido', 'aviso'].includes(estadoDe(e))) { r.set(e.id, { ...mejor, callado: true }); continue; }
      cajas.push([mejor.x - w / 2, mejor.y - h / 2, mejor.x + w / 2, mejor.y + h / 2]);
      r.set(e.id, mejor);
    }
    return r;
  });
  const elige = (n: string) => (ap = ap === n ? '' : n);
</script>

<div class="plano-wifi">
  <div class="fila pisos" role="group" aria-label={di('casa.piso')}>{#each PISOS as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => (elegido = p.id)}>{p.titulo}</button>{/each}
    <p class="leyenda">{#each [['buena', di('casa.buena')], ['regular', di('casa.regular')], ['mala', di('casa.mala')], ['sin_senal', di('casa.sinSenalMedida')], ['sin_clientes', di('casa.sinClientes')]] as [k, t] (k)}<span class={k}><i></i>{t}</span>{/each}</p></div>
  <div class="caja" class:chica bind:clientWidth={ancho}>
    <Plano {piso} etiqueta={di('casa.planoWiFi')} rol="group" ocupado={iconos} {chica}>
      <defs>{#each ['buena', 'regular', 'mala', 'sin_senal', 'sin_clientes'] as k (k)}<radialGradient id="halo-{k}"><stop class="g {k}" offset="0" stop-opacity="0.5" /><stop class="g {k}" offset="0.6" stop-opacity="0.2" /><stop class="g {k}" offset="1" stop-opacity="0" /></radialGradient>{/each}</defs>
      {#each aqui as e (e.id)}{@const a = deAp.get(e.id)}{@const q = sitio.get(e.id)!}{#if a}<circle data-crece="halo" class="halo {a.calidad}" cx={q.x} cy={q.y} r="210" fill="url(#halo-{a.calidad})" />{/if}{/each}
      {#each aqui as e (e.id)}{@const s = estadoDe(e)}{@const q = sitio.get(e.id)!}
        <a href={e.flujos.length ? '/camaras' : `/equipos/${e.id}`} aria-label="{e.nombre}, {ESTADO[s].toLowerCase()}" class="eq {s}">
          <g transform={k === 1 ? undefined : `translate(${q.x} ${q.y}) scale(${k}) translate(${-q.x} ${-q.y})`}><circle cx={q.x} cy={q.y} r="17" /><path class="ico" transform="translate({q.x - 11} {q.y - 11}) scale(0.92)" d={ICONOS[e.icono] ?? ICONOS.equipo} /><path class="led" d="M{q.x + 14} {q.y - 22}l7 7-7 7-7-7z" /></g>
          {#if !deAp.has(e.id)}{@const l = letreros.get(e.id)!}<text class:callado={l.callado} x={l.x} y={l.y + 6 * k}>{e.nombre}</text>{/if}
        </a>
      {/each}
      {#each aqui as e (e.id)}{@const a = deAp.get(e.id)}{#if a}{@const l = letreros.get(e.id)!}{@const t = texto(a)}
        <g class="cifra" role="button" tabindex="0" aria-label={chica ? `${t[0]}${visto(a)} (${t[1]})` : undefined} aria-pressed={ap === a.nombre} onclick={() => elige(a.nombre)} onkeydown={(v) => { if (v.key === 'Enter' || v.key === ' ') { v.preventDefault(); elige(a.nombre); } }}><rect x={l.x - l.w / 2} y={l.y - l.h / 2} width={l.w} height={l.h} /><text class="n" x={l.x} y={l.y - 4 * k}>{t[0]}</text><text x={l.x} y={l.y + 16 * k}>{visto(a)}</text></g>{/if}
      {/each}
    </Plano>
  </div>
</div>

<style>
  .plano-wifi { margin-bottom: 3rem; } .pisos { margin-bottom: 1rem; } .caja { border: 1px solid var(--filo); overflow-x: auto; }
  .leyenda { display: flex; flex-wrap: wrap; gap: 0.3rem 1.2rem; margin: 0 0 0 auto; font-size: 0.82rem; color: var(--t2); } .leyenda span { display: inline-flex; align-items: center; gap: 0.45rem; } .leyenda i { width: 0.7rem; height: 0.7rem; border-radius: 50%; background: currentColor; } .leyenda .buena i { color: var(--ok); } .leyenda .regular i { color: var(--aviso); } .leyenda .mala i { color: var(--caido); } .leyenda .sin_senal i { color: #8fa3b8; } .leyenda .sin_clientes i { color: var(--t3); }
  .g.buena { stop-color: var(--ok); } .g.regular { stop-color: var(--aviso); } .g.mala { stop-color: var(--caido); } .g.sin_senal { stop-color: #8fa3b8; } .g.sin_clientes { stop-color: var(--t3); }
  .halo { pointer-events: none; transform-box: fill-box; transform-origin: center; }
  .eq { cursor: pointer; outline: none; } .eq circle { fill: #0b0b0e; stroke: var(--filo-fuerte); stroke-width: 2; } .eq:hover circle, .eq:focus-visible circle { stroke: var(--luz); stroke-width: 3; } .ico { fill: none; stroke: var(--metal); stroke-width: 1.7; }
  .led { fill: var(--t3); stroke: #08080a; stroke-width: 2; } .ok .led { fill: var(--ok); } .aviso .led { fill: var(--aviso); } .caido .led { fill: var(--caido); }
  text { fill: var(--t1); font: 500 17px var(--texto-f); text-anchor: middle; paint-order: stroke; stroke: #0c0c0f; stroke-width: 4px; }
  .chica text { font-size: 25px; } .chica .cifra text { font-size: 24px; } .callado { opacity: 0; } .eq:hover .callado, .eq:focus-visible .callado { opacity: 1; } .cifra { cursor: pointer; outline: none; } .cifra rect { fill: #08080a; stroke: var(--filo-fuerte); stroke-width: 1.5; } .cifra .n { fill: var(--luz); font-family: var(--titulos); } .cifra text { stroke: none; font-size: 16px; } .cifra:hover rect, .cifra:focus-visible rect { stroke: var(--hondo); stroke-width: 2.5; } .cifra[aria-pressed='true'] rect { stroke: var(--metal); stroke-width: 2.5; fill: #15130e; } .cifra:focus-visible rect { stroke: var(--luz); stroke-width: 4.5; }
  @media (max-width: 700px) { .caja :global(.hoja) { width: 54rem; } }
</style>
