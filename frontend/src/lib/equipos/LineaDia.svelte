<script lang="ts">
  // Las últimas 24 horas, siempre a escala: un hueco es que no hay dato.
  import { di } from '#lib/idioma/idioma.svelte';
  import { PISOS } from '#lib/casa/iso';
  import { hora, momento } from '#lib/formato';
  type Franja = { desde: string; hasta: string; enCasa: boolean; piso: string | null };
  let { l }: { l: Franja[] } = $props();
  const DIA = 864e5;
  let ahora = $state(Date.now()), recibida = $state(Date.now());
  $effect(() => { void l; ahora = recibida = Date.now(); const t = setInterval(() => (ahora = Date.now()), 60_000); return () => clearInterval(t); });
  const x = (t: string) => Math.max(0, Math.min(100, ((new Date(t).getTime() - (ahora - DIA)) / DIA) * 100));
  const n = (p: string | null) => PISOS.findIndex((y) => y.id === p);
  /** Contrato 1.16: lo que ninguna franja cubre no se midió; no es «fuera». Menos de 2 min es el paso entre lecturas. */
  const huecos = $derived.by(() => {
    if (!l.length) return [];
    const r: { desde: number; hasta: number }[] = [];
    let va = ahora - DIA;
    for (const t of [...l].sort((a, b) => Date.parse(a.desde) - Date.parse(b.desde))) {
      const d = Date.parse(t.desde);
      if (d - va > 12e4) r.push({ desde: va, hasta: d });
      va = Math.max(va, Date.parse(t.hasta));
    }
    if (recibida - va > 12e4) r.push({ desde: va, hasta: recibida }); // lo que pasó después de pedir la lista no se sabe aún: no es un hueco
    return r;
  });
  const dicho = $derived([...l.filter((t) => t.enCasa).map((t) => di('equipos.deA', { piso: piso(t.piso), desde: momento(t.desde), hasta: hora(t.hasta) })), ...huecos.map((h) => di('equipos.sinDatosDeA', { desde: hora(new Date(h.desde).toISOString()), hasta: hora(new Date(h.hasta).toISOString()) }))].join('; ') || (l.length ? di('equipos.fueraTodoDia') : di('equipos.sinDatoUltimoDia')));
  const piso = (p: string | null) => PISOS.find((y) => y.id === p)?.titulo ?? di('equipos.casa');
</script>

<div class="linea" role="img" aria-label={dicho}>{#each l as t (t.desde)}{#if t.enCasa}<i class={n(t.piso) < 0 ? 'sin-piso' : `p${n(t.piso)}`} style:left="{x(t.desde)}%" style:width="max(2px, {x(t.hasta) - x(t.desde)}%)" title={di('equipos.deA', { piso: piso(t.piso), desde: hora(t.desde), hasta: hora(t.hasta) })}></i>{:else}<i class="fuera" style:left="{x(t.desde)}%" style:width="max(2px, {x(t.hasta) - x(t.desde)}%)"></i>{/if}{/each}{#each huecos as h (h.desde)}<i class="hueco" style:left="{x(new Date(h.desde).toISOString())}%" style:width="max(2px, {x(new Date(h.hasta).toISOString()) - x(new Date(h.desde).toISOString())}%)" title={di('equipos.sinDatosDeA', { desde: hora(new Date(h.desde).toISOString()), hasta: hora(new Date(h.hasta).toISOString()) })}></i>{/each}{#if !l.length}<span class="nada">{di('equipos.sinDato')}</span>{/if}</div>
<div class="eje" aria-hidden="true"><span>{di('equipos.hace24H')}</span><span>{di('equipos.hace12H')}</span><span>{di('equipos.ahora')}</span></div>

<style>
  .linea { position: relative; height: 1.2rem; border-bottom: 1px solid var(--filo-fuerte); } i { position: absolute; inset-block: 0; background: var(--hondo); } .p1 { background: var(--metal); } .p2 { background: #8fa3b8; } .sin-piso { background: none; border: 1px solid var(--hondo); } .fuera { inset-block: auto 0; height: 2px; background: var(--filo-fuerte); } .hueco { background: repeating-linear-gradient(135deg, var(--filo) 0 3px, transparent 3px 7px); } .nada { font-size: 0.78rem; color: var(--t3); }
  .eje { display: flex; justify-content: space-between; padding-top: 0.3rem; font-size: 0.75rem; color: var(--t3); }
</style>
