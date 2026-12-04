<script lang="ts">
  // Línea de tiempo de la configuración: qué cambió, quién, desde dónde y qué renglones. Lo que no se sabe, se dice.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { enDireccion } from '#lib/estado/direccion';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { fechaCorta, fechas, hora, momento, porIdioma } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  import Pie from '#lib/componentes/Pie.svelte';
  import Renglon from './Renglon.svelte';
  type C = E['CambioLinea'];
  const pide = page.url.searchParams, EQ = ['switch', 'ewc'] as const, TI = ['accion', 'plan', 'sesion', 'renglones', 'guardado', 'inventario', 'efecto', 'version'] as const;
  const uno = <T extends string>(l: readonly T[], v: string | null): T | '' => l.find((x) => x === v) ?? '';
  const dia = (v: string | null) => (v && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v)) ? v : '');
  let equipo = $state(uno(EQ, pide.get('equipo'))), tipo = $state(uno(TI, pide.get('tipo'))), quien = $state((pide.get('quien') ?? '').slice(0, 64)), desde = $state(dia(pide.get('desde'))), hasta = $state(dia(pide.get('hasta'))), q = $state((pide.get('q') ?? '').slice(0, 64)), otros = $state(pide.get('otros') === 'si');
  let quienes = $state.raw<string[]>([]) /* equipo y tipo son listas fijas: del servidor solo sirve quién */, comparable = $state<string | null>(null), hayNuevos = $state(false), angosto = $state(false);
  // El día es el de aquí: de la medianoche del primero a la del que sigue al último.
  const inicio = (d: string) => new Date(`${d}T00:00:00`).toISOString(), final = (d: string) => new Date(new Date(`${d}T00:00:00`).getTime() + 864e5 - 1).toISOString();
  const p = new Paginas<C>(async (cursor) => {
    const x = await pedir(api.GET('/operacion/linea-tiempo', { params: { query: { limite: 100, cursor, equipo: equipo || undefined, quien: quien || undefined, tipo: tipo || undefined, desde: desde ? inicio(desde) : undefined, hasta: hasta ? final(hasta) : undefined, q: q.trim() || undefined } } }));
    quienes = x.opciones.quienes;
    comparable = x.comparableDesde;
    return x;
  });
  let escribe: ReturnType<typeof setTimeout> | undefined;
  const empieza = () => { hayNuevos = false; void p.empezar(); };
  $effect(() => { untrack(empieza); return () => clearTimeout(escribe); });
  function filtra(espera = 0) { clearTimeout(escribe); escribe = setTimeout(() => { enDireccion({ equipo, quien, tipo, desde, hasta, q: q.trim(), otros: otros ? 'si' : '' }); empieza(); }, espera); }
  // Lo nuevo no mueve lo que se lee: se ofrece.
  $effect(() => vivo.al('inventario', (d) => { if (d.objeto === 'linea' || d.objeto === 'todo') hayNuevos = true; }));
  const deOtros = $derived(otros || tipo === 'inventario' || tipo === 'efecto' || tipo === 'version');
  const vistos = $derived(p.datos.filter((c) => c.carril === 'configuracion' || deOtros));
  const o = porIdioma((r) => new Intl.ListFormat(r, { type: 'disjunction' }));
  const DIA = fechas({ weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
  const clave = (c: string) => new Date(c).toDateString();
  const dias = $derived(vistos.reduce<{ k: string; l: C[] }[]>((r, c) => { const k = clave(c.hasta ?? c.cuando), u = r.at(-1); if (u?.k === k) u.l.push(c); else r.push({ k, l: [c] }); return r; }, []));
  const EQUIPO = { switch: () => di('operacion.equipoSwitch'), ewc: () => di('operacion.equipoEwc'), otro: () => di('operacion.equipoOtro') }, TIPO: Record<C['tipo'], () => string> = { accion: () => di('operacion.tipoAccion'), plan: () => di('operacion.tipoPlan'), sesion: () => di('operacion.tipoSesion'), renglones: () => di('operacion.tipoRenglones'), guardado: () => di('operacion.tipoGuardado'), inventario: () => di('operacion.tipoInventario'), efecto: () => di('operacion.tipoEfecto'), version: () => di('operacion.tipoVersion') };
  const ORIGEN: Record<C['origenes'][number]['tipo'], () => string> = { accion: () => di('operacion.origenAccion'), plan: () => di('operacion.origenPlan'), respaldo: () => di('operacion.origenRespaldo'), syslog: () => di('operacion.origenSyslog'), revision: () => di('operacion.origenRevision'), evento: () => di('operacion.origenEvento'), version: () => di('operacion.origenVersion') };
  const nombre = (m: object, k: string) => (Object.hasOwn(m, k) ? (m as Record<string, () => string>)[k]!() : k);
  const falta = (c: C, campo: string) => c.noSeSabe.find((x) => x.campo === campo);
  const hayMas = (c: C) => c.bloques.length || c.candidatos.length || c.enlazados.length || c.noSeSabe.length || c.origenes.length || c.respaldoA || c.equipoId;
  // Sin prueba no hay autor: se dice quiénes pudieron ser.
  const pudo = (c: C) => { const l = [...new Set(c.candidatos.map((x) => x.quien ?? di('operacion.alguienSinNombre')))]; return l.length > 2 ? di('operacion.unoDe', { n: c.candidatos.length }) : di('operacion.pudoSerQuien', { quienes: o().format(l) }); };
  const quita = () => { equipo = ''; tipo = ''; quien = desde = hasta = q = ''; filtra(); };
  const hayFiltros = $derived(!!(equipo || tipo || quien || desde || hasta || q.trim()));
</script>

<form class="filtros" role="search" aria-label={di('operacion.filtrosLinea')} onsubmit={(e) => { e.preventDefault(); filtra(); }}>
  <label class="etiqueta">{di('operacion.equipo')}<select class="campo" bind:value={equipo} onchange={() => filtra()}><option value="">{di('operacion.todos')}</option>{#each EQ as x (x)}<option value={x}>{EQUIPO[x]()}</option>{/each}</select></label>
  <label class="etiqueta">{di('operacion.quien')}<select class="campo" bind:value={quien} onchange={() => filtra()}><option value="">{di('operacion.cualquiera')}</option>{#each [...new Set([...(quien ? [quien] : []), ...(quienes)])] as x (x)}<option>{x}</option>{/each}</select></label>
  <label class="etiqueta">{di('operacion.que')}<select class="campo" bind:value={tipo} onchange={() => filtra()}><option value="">{di('operacion.todo')}</option>{#each TI as x (x)}<option value={x}>{TIPO[x]()}</option>{/each}</select></label>
  <label class="etiqueta">{di('operacion.delDia')}<input class="campo" type="date" bind:value={desde} max={hasta || undefined} onchange={() => filtra()} /></label>
  <label class="etiqueta">{di('operacion.alDia')}<input class="campo" type="date" bind:value={hasta} min={desde || undefined} onchange={() => filtra()} /></label>
  <label class="etiqueta crece">{di('operacion.texto')}<input class="campo" bind:value={q} maxlength="64" autocomplete="off" oninput={() => filtra(350)} /></label>
  <label class="casilla"><input type="checkbox" bind:checked={otros} onchange={() => filtra()} /> {di('operacion.verOtros')}</label>
  {#if hayFiltros}<button type="button" class="boton chico plano" onclick={quita}>{di('operacion.quitarFiltros')}</button>{/if}
</form>
<div role="status">{#if hayNuevos}<button class="boton chico" onclick={empieza}><Icono n="reloj" t={16} /> {di('operacion.hayCambiosNuevos')}</button>{/if}</div>

<div bind:clientWidth={null, (w: number) => { angosto = w < 760; }}>
  {#each dias as d (d.k)}
    <h3>{DIA.format(new Date(d.l[0]!.hasta ?? d.l[0]!.cuando))}</h3>
    <ul>
      {#each d.l as c (c.id)}
        <li class:otro={c.carril === 'otros'}>
          <details class="plegable">
            <summary>
              <time class="nums">{c.hasta ? di('operacion.entre', { de: fechaCorta(c.cuando), a: fechaCorta(c.hasta) }) : hora(c.cuando)}</time>
              <span class="crece"><b>{c.que}</b>{#if c.quedoIgual}<small>{di('operacion.quedoIgual')}</small>{/if}{#if c.sinComprobar}<small class="t-aviso">{di('operacion.sinComprobar')}</small>{/if}</span>
              <span class="tenue">{nombre(EQUIPO, c.equipo)}</span>
              <span class="tenue q">{c.quien ?? (c.candidatos.length ? pudo(c) : c.carril === 'otros' ? '' : di('operacion.noSeSabeQuien'))}{c.desde ? di('operacion.desdeDonde', { desde: c.desde }) : ''}</span>
            </summary>
            {#if hayMas(c)}<div class="mas">
              {#if c.candidatos.length}<p>{di('operacion.pudoSer')}</p><ul class="cand">{#each c.candidatos as x, i (i)}<li>{x.quien ?? di('operacion.alguienSinNombre')}{x.desde ? di('operacion.desdeDonde', { desde: x.desde }) : ''}, {momento(x.cuando)}</li>{/each}</ul>{/if}
              {#each c.bloques as b (b.bloque)}<h4 class="mono">{b.bloque}</h4><div class="cod">{#each b.filas as f, i (i)}<Renglon {f} {angosto} />{/each}</div>{/each}
              {#if c.corta}<p class="apunte">{di('operacion.hayMasRenglones')}</p>{/if}
              {#if c.respaldoA && c.respaldoB}<a class="boton chico" href="/operacion/respaldos?{new URLSearchParams({ equipo: c.equipo, a: c.respaldoA, b: c.respaldoB })}"><Icono n="comparar" t={16} /> {di('operacion.compararEnteros')}</a>{/if}
              {#if c.equipoId}<a class="boton chico" href="/equipos/{c.equipoId}">{di('operacion.abrirFicha')}</a>{/if}
              {#each c.noSeSabe as x (x.campo)}<p class="apunte"><Icono n="desconocido" t={16} /> {x.campo === 'quien' ? di('operacion.noSeSabeQuien') : x.campo === 'desde' ? di('operacion.noSeSabeDesde') : x.campo === 'bloques' ? di('operacion.noSeSabeRenglones') : di('operacion.noSeSabeCuando')}: {x.motivo}</p>{/each}
              {#if !c.bloques.length && !falta(c, 'bloques') && c.carril === 'configuracion' && c.tipo !== 'guardado' && !c.quedoIgual}<p class="apunte">{di('operacion.sinRenglones')}</p>{/if}
              {#each c.enlazados as x, i (i)}<p class="tenue"><Icono n="flecha" t={14} /> {hora(x.cuando)} {x.texto}</p>{/each}
              {#if c.origenes.length}<p class="muy-tenue">{di('operacion.seSabePor', { origenes: [...new Set(c.origenes.map((o) => nombre(ORIGEN, o.tipo)))].join(', ') })}</p>{/if}
            </div>{/if}
          </details>
        </li>
      {/each}
    </ul>
  {/each}
</div>
{#if p.listo && p.datos.length && !vistos.length}<p class="vacio">{di('operacion.soloHayOtros')}</p>{/if}
<Pie {p} vacio={hayFiltros ? di('operacion.ningunCambioEsosFiltros') : di('operacion.nadieHaTocadoConfiguracion')} />
{#if comparable && p.listo && !p.siguiente && p.datos.length}<p class="muy-tenue">{di('operacion.comparableDesde', { desde: DIA.format(new Date(comparable)) })}</p>{/if}

<style>
  .filtros { display: flex; flex-wrap: wrap; align-items: end; gap: 0.8rem 1rem; margin-bottom: 1.2rem; } .filtros .etiqueta { min-width: 9rem; flex: 0 1 auto; } .filtros .campo { width: 100%; min-width: 0; } .filtros .crece { flex: 1 1 14rem; }
  h3 { margin: 1.8rem 0 0.3rem; font-size: 0.95rem; color: var(--t2); font-weight: 450; } li { border-bottom: 1px solid var(--filo); } .otro b { font-weight: 400; color: var(--t2); }
  summary b { font-weight: 500; } time { min-width: 6.5rem; color: var(--t3); } small { display: block; color: var(--t3); } .q { min-width: 12rem; }
  .mas { display: grid; gap: 0.6rem; padding: 0.2rem 0 1.4rem; justify-items: start; } .mas > * { margin: 0; } .cod { width: 100%; padding: 0.4rem 0; border: 1px solid var(--filo-fuerte); background: #0a0a0c; font: 400 0.82rem/1.65 var(--mono); } .cand { display: grid; gap: 0.2rem; } .cand li { border: 0; color: var(--t2); } h4 { font-size: 0.85rem; font-weight: 500; color: var(--t2); }
  @media (max-width: 700px) { .filtros .etiqueta { flex: 1 1 44%; min-width: 0; } .q { min-width: 0; flex-basis: 100%; padding-left: 1.45rem; } time { min-width: 0; } }
</style>
