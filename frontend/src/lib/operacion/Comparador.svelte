<script lang="ts">
  // Lado a lado, numerado, con lo distinto marcado dentro de la línea, mapa de diferencias, saltos, buscador y «solo diferencias».
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import Icono from '#lib/componentes/Icono.svelte';
  import { onDestroy, tick, untrack } from 'svelte';
  import { Buscador } from './buscador.svelte';
  import { LARGO } from './buscar';
  import Renglon from './Renglon.svelte';
  import { bloques, renglones } from './comparar';
  let { d, nombreDe, alCerrar }: { d: E['Comparacion']; nombreDe: (id: string) => string; alCerrar: () => void } = $props();
  let solo = $state(false), soloHalla = $state(false), q = $state(''), regex = $state(false), mayus = $state(false), en = $state(-1), caja = $state<HTMLElement>(), campo = $state<HTMLInputElement>(), angosto = $state(false);
  const bs = $derived(bloques(d.filas));
  const total = $derived(d.cuenta.cambia + d.cuenta.quita + d.cuenta.agrega);
  const actual = $derived(en >= 0 ? bs[en] : undefined);
  const busca = untrack(() => new Buscador(d.filas));
  onDestroy(() => { busca.soltar(); voy++; mira?.disconnect(); });
  const r = $derived(busca.resultado);
  const hs = $derived(new Map(r.filas.map((h) => [h.i, h])));
  const filtra = $derived(soloHalla && !!q && !r.error);
  const NADIE = new Set<number>();
  const rs = $derived(renglones(d.filas, solo, solo || filtra ? new Set(hs.keys()) : NADIE, filtra));
  // Miles de líneas van por bloques: solo está pintado lo que se ve y lo de junto; los demás guardan su alto.
  const BLOQUE = 100, MUCHAS = 600, RENGLON = 22;
  const porBloque = $derived(rs.length > MUCHAS ? Array.from({ length: Math.ceil(rs.length / BLOQUE) }, (_, k) => rs.slice(k * BLOQUE, (k + 1) * BLOQUE)) : [rs]);
  let cerca = $state.raw(new Set([0, 1]));
  const altos: number[] = [];
  $effect.pre(() => { void porBloque; void angosto; altos.length = 0; });
  let mira: IntersectionObserver | undefined;
  function vigila(k: number) {
    return (e: HTMLElement) => {
      mira ??= new IntersectionObserver((l) => {
        const s = new Set(cerca);
        for (const x of l) { const n = Number((x.target as HTMLElement).dataset.bloque); if (x.isIntersecting) s.add(n); else { if (s.delete(n)) altos[n] = (x.target as HTMLElement).offsetHeight; } }
        if (s.size !== cerca.size || [...s].some((n) => !cerca.has(n))) cerca = s;
      }, { root: caja, rootMargin: '800px 0px' });
      e.dataset.bloque = String(k);
      mira.observe(e);
      return () => mira?.unobserve(e);
    };
  }
  // Se va de línea en línea: las dos columnas se mueven juntas. Con «solo» lo que queda a la vista.
  const paradas = $derived(rs.flatMap((x) => (x.tipo === 'fila' && hs.has(x.i) ? [x.i] : [])));
  let en2 = $state(-1);
  $effect(() => { const o = { regex, mayus }, texto = q; untrack(() => busca.buscar(texto, o)); });
  $effect(() => { void r; const n = paradas.length; untrack(() => { en2 = n ? 0 : -1; if (n) requestAnimationFrame(() => ver(paradas[0]!)); }); });
  const aqui = $derived(en2 >= 0 ? paradas[en2] : undefined);

  let voy = 0;
  /** Se pinta su bloque, se va, y se vuelve a centrar: al pintarse lo de junto cambia de alto. */
  async function ver(i: number, n = ++voy) {
    const k = Math.floor(rs.findIndex((x) => x.tipo === 'fila' && x.i === i) / BLOQUE);
    if (porBloque.length > 1 && k >= 0 && !cerca.has(k)) cerca = new Set([...cerca, k]);
    await tick();
    for (let veces = porBloque.length > 1 ? 3 : 1; veces && n === voy; veces--) {
      caja?.querySelector(`[data-i="${i}"]`)?.scrollIntoView({ block: 'center' });
      if (veces > 1) await new Promise((ok) => setTimeout(ok, 60));
    }
  }
  function ir(paso: number) { if (!bs.length) return; en = en < 0 ? (paso > 0 ? 0 : bs.length - 1) : (en + paso + bs.length) % bs.length; ver(bs[en]!.desde); }
  function irHallado(paso: number) { if (!paradas.length) return; en2 = (Math.max(0, en2) + paso + paradas.length) % paradas.length; ver(paradas[en2]!); }
  function tecla(e: KeyboardEvent) {
    if (document.querySelector('dialog[open]')) return;
    const enCampo = e.target === campo;
    if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'f') { e.preventDefault(); campo?.focus(); campo?.select(); }
    else if (e.key === 'F3' || (e.key === 'Enter' && enCampo)) { e.preventDefault(); irHallado(e.shiftKey ? -1 : 1); }
    else if (e.key === 'Escape' && enCampo) { e.preventDefault(); if (q) q = ''; else caja?.focus(); }
    else if ((e.target as HTMLElement).closest('input, select, dialog') || e.ctrlKey || e.metaKey || e.altKey) return;
    else if (e.key === 'n') ir(1);
    else if (e.key === 'p') ir(-1);
  }
  const dicho = $derived.by(() => {
    if (!q) return '';
    if (busca.buscando) return di('operacion.buscando');
    if (r.error) return r.error === 'tarda' ? di('operacion.expresionTarda') : di('operacion.expresionMala');
    if (!r.filas.length) return di('operacion.nadaHallado');
    if (filtra && solo && !paradas.length) return di('operacion.sinCruce');
    return `${di('operacion.halladasLados', { a: r.a, b: r.b })}${r.corta ? di('operacion.halladasCorta') : ''}`;
  });
  const enLinea = $derived.by(() => { const f = aqui === undefined ? undefined : d.filas[aqui]; return f ? di('operacion.enLineaDe', { en: en2 + 1, de: paradas.length, linea: [f.na, f.nb].filter((x) => x != null).filter((x, k, l) => l.indexOf(x) === k).join(' / ') }) : ''; });
</script>

<svelte:window onkeydown={tecla} />
<section class="comp llega" aria-label={di('operacion.comparacion')}>
  <div class="arriba">
    <button class="boton chico" onclick={alCerrar}><Icono n="atras" t={16} /> {di('operacion.respaldos')}</button>
    <p class="cuenta">{#if total}<b class="cambia">{di('operacion.cambiadas', { n: d.cuenta.cambia })}</b><b class="quita">{di('operacion.quitadas', { n: d.cuenta.quita })}</b><b class="agrega">{di('operacion.agregadas', { n: d.cuenta.agrega })}</b>{:else}<b class="t-ok">{di('operacion.sonIguales')}</b>{/if}</p>
    <div class="fila mandos">
      <button class="boton chico" aria-pressed={solo} onclick={() => { solo = !solo; en = -1; }}>{di('operacion.soloDiferencias')}</button>
      <button class="boton chico icono" disabled={!bs.length} aria-label={di('operacion.diferenciaAnteriorP')} title={di('operacion.anteriorP')} onclick={() => ir(-1)}><Icono n="arriba" t={18} /></button>
      <span class="nums tenue pos">{bs.length ? di('operacion.enDe', { en: en + 1 || '·', de: bs.length }) : '0'}</span>
      <button class="boton chico icono" disabled={!bs.length} aria-label={di('operacion.diferenciaSiguienteN')} title={di('operacion.siguienteN')} onclick={() => ir(1)}><Icono n="abajo" t={18} /></button>
    </div>
  </div>
  <div class="busca" role="search">
    <label class="buscador" class:mal={!!r.error && !!q}><span class="solo-lector">{di('operacion.buscarDos')}</span><Icono n="buscar" t={16} /><input class="campo" bind:this={campo} bind:value={q} maxlength={LARGO} placeholder={di('operacion.buscarLinea')} aria-invalid={!!r.error && !!q} aria-describedby="dicho-busca" autocomplete="off" autocapitalize="none" spellcheck="false" enterkeyhint="search" /></label>
    <div class="fila modos">
      <button class="boton chico" aria-pressed={mayus} title={di('operacion.distinguirMayusculas')} aria-label={di('operacion.distinguirMayusculas')} onclick={() => (mayus = !mayus)}>Aa</button>
      <button class="boton chico mono" aria-pressed={regex} title={di('operacion.expresionRegular')} aria-label={di('operacion.expresionRegular')} onclick={() => (regex = !regex)}>.*</button>
      <button class="boton chico" aria-pressed={soloHalla} onclick={() => (soloHalla = !soloHalla)}>{di('operacion.soloHallado')}</button>
      <button class="boton chico icono" disabled={!paradas.length} aria-label={di('operacion.halladoAnterior')} title={di('operacion.halladoAnterior')} onclick={() => irHallado(-1)}><Icono n="arriba" t={18} /></button>
      <button class="boton chico icono" disabled={!paradas.length} aria-label={di('operacion.halladoSiguiente')} title={di('operacion.halladoSiguiente')} onclick={() => irHallado(1)}><Icono n="abajo" t={18} /></button>
    </div>
    <p class="dicho" id="dicho-busca" role="status"><span class:t-aviso={!!r.error && !!q}>{dicho}</span>{#if enLinea}<span class="tenue">&nbsp;{enLinea}</span>{/if}</p>
  </div>
  <div class="marco-c" bind:clientWidth={null, (w: number) => { angosto = w < 760; }}>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="lineas" class:angosto bind:this={caja} tabindex="0" role="region" aria-label={di('operacion.contra', { a: nombreDe(d.a), b: nombreDe(d.b) })}>
      <div class="lados"><b>{nombreDe(d.a)}</b><b>{nombreDe(d.b)}</b></div>
      {#each porBloque as xs, k (k)}<div {@attach vigila(k)} style:height={cerca.has(k) || porBloque.length === 1 ? undefined : `${altos[k] ?? xs.length * RENGLON}px`}>{#if cerca.has(k) || porBloque.length === 1}
      {#each xs as x (`${x.tipo}${x.i}`)}
        {#if x.tipo === 'hueco'}<button class="hueco" onclick={() => { solo = soloHalla = false; }}>{x.iguales ? di('operacion.lineasIguales', { n: x.n }) : di('operacion.lineasOcultas', { n: x.n })}</button>
        {:else}<Renglon f={x.f} i={x.i} hallado={hs.get(x.i)} {angosto} aqui={x.i === aqui} actual={!!actual && x.i >= actual.desde && x.i <= actual.hasta} />
        {/if}
      {/each}
      {/if}</div>{/each}
    </div>
    {#if !solo && d.filas.length}
      <div class="mapa" aria-hidden="true">{#each bs as b, k (b.desde)}<button tabindex="-1" title={di('operacion.irDiferencia', { k: k + 1 })} class={b.t} class:aqui={k === en} style:top="{(b.desde / d.filas.length) * 100}%" style:height="max(3px, {((b.hasta - b.desde + 1) / d.filas.length) * 100}%)" onclick={() => { en = k; ver(b.desde); }}></button>{/each}</div>
    {/if}
  </div>
</section>

<style>
  .arriba { display: flex; flex-wrap: wrap; align-items: center; gap: 0.8rem 1.6rem; margin-bottom: 1rem; } .cuenta { display: flex; gap: 1.3rem; margin: 0; flex: 1; } .cuenta b { font-weight: 500; }
  .cuenta .cambia { color: var(--aviso); } .cuenta .quita { color: var(--caido); } .cuenta .agrega { color: var(--ok); } .pos { min-width: 4.5rem; text-align: center; font-size: 0.85rem; }
  .busca { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 0.9rem; margin-bottom: 0.9rem; } .buscador { position: relative; display: flex; align-items: center; } .buscador :global(svg) { position: absolute; left: 0.8rem; color: var(--t3); } .buscador .campo { width: 17rem; min-height: 2.25rem; padding-left: 2.3rem; font: 400 0.88rem var(--mono); } .mal .campo { border-color: var(--aviso); } .modos { gap: 0.4rem; } .dicho { margin: 0; min-height: 1.4em; font-size: 0.85rem; }
  .marco-c { position: relative; border: 1px solid var(--filo-fuerte); background: #0a0a0c; }
  .lineas { height: max(26rem, calc(100dvh - 24rem)); overflow: auto; padding-right: 14px; font: 400 0.82rem/1.65 var(--mono); outline-offset: -2px; }
  .lados { position: sticky; top: 0; z-index: 2; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); column-gap: 1.6rem; background: #111014; border-bottom: 1px solid var(--filo-fuerte); font: 500 0.88rem var(--texto-f); } .lados b { padding: 0.7rem 0 0.7rem 4rem; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .hueco { display: block; width: 100%; min-height: 2rem; padding: 0; border: 0; border-block: 1px solid var(--filo); background: #0d0d10; color: var(--t3); font: 400 0.8rem var(--texto-f); cursor: pointer; } .hueco:hover { color: var(--t1); }
  .mapa { position: absolute; top: 2.9rem; bottom: 0; right: 0; width: 12px; border-left: 1px solid var(--filo); background: #0a0a0c; } .mapa button { position: absolute; left: 1px; right: 1px; padding: 0; border: 0; cursor: pointer; } .mapa .cambia { background: var(--aviso); } .mapa .quita { background: var(--caido); } .mapa .agrega { background: var(--ok); } .mapa .aqui { box-shadow: 0 0 0 2px var(--luz); }
  /* angosto: una columna, primero lo de antes y debajo lo nuevo */
  .angosto .lados { grid-template-columns: minmax(0, 1fr); } .angosto .lados b { padding: 0.4rem 1rem; } .angosto .lados b:first-child { color: #ffb3a5; } .angosto .lados b:last-child { color: #b9dcb5; }
  @media (max-width: 700px) { .mandos, .busca { width: 100%; } .buscador, .buscador .campo { width: 100%; } .modos { width: 100%; } .dicho { width: 100%; } .cuenta { flex-basis: 100%; order: 3; flex-wrap: wrap; } .lineas { font-size: 0.76rem; } }
</style>
