<script lang="ts">
  // Lo leído y lo escrito a mano, en renglones que no se mezclan. Lo que no se sabe, se dice.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
  import { fecha, fechaLarga, hace } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  import Pie from '#lib/componentes/Pie.svelte';
  import { dia, diceGarantia, enlace, vence } from './ficha';
  let { e, alEditar }: { e: E['Equipo']; alEditar?: () => void } = $props();
  const id = untrack(() => e.id), path = { equipo: id };
  const r = usar(`versiones:${id}`, () => pedir(api.GET('/equipos/{equipo}/versiones', { params: { path } })), 'inventario');
  const p = new Paginas<E['CambioVersion']>((cursor) => pedir(api.GET('/equipos/{equipo}/versiones', { params: { path, query: { cursor } } })));
  type Campo = 'so' | 'version' | 'serie' | 'modelo';
  const NOMBRE: Record<Campo, () => string> = { so: () => di('comun.sistema'), version: () => di('comun.version'), serie: () => di('comun.serie'), modelo: () => di('comun.modelo') };
  const FUENTE: Record<E['FuenteVersion'], () => string> = { snmp: () => di('equipos.fuente_snmp'), restconf: () => di('equipos.fuente_restconf'), sistema: () => di('equipos.fuente_sistema'), ipp: () => di('equipos.fuente_ipp'), onvif: () => di('equipos.fuente_onvif'), agente: () => di('equipos.fuente_agente') };
  const fuente = (f: E['FuenteVersion']) => (Object.hasOwn(FUENTE, f) ? FUENTE[f]() : f);
  const l = $derived(e.softwareLeido ?? null);
  const datos = $derived(([['version', e.softwareVersion], ['so', e.softwareSO], ['serie', e.serie]] as const).map(([k, mano]) => ({ k, leido: l?.[k] || null, mano: mano || null, por: r.datos?.escrito[k] ?? null })).filter((x) => x.leido || x.mano || x.k === 'version'));
  const docs = $derived(e.documentos ?? []), vacia = $derived(!l && !datos.some((x) => x.mano) && !e.compra && !e.garantia && !e.etiquetas?.length && !docs.length);
</script>

<section>
  <div class="cabeza"><h2>{di('equipos.ficha')}</h2>{#if vacia && alEditar}<button class="boton chico" onclick={alEditar}><Icono n="mas" t={16} /> {di('equipos.agregarDatos')}</button>{/if}</div>
  <dl class="datos">
    {#each datos as x (x.k)}<div><dt>{NOMBRE[x.k]()}</dt><dd>
      {#if x.leido && l}<p><span class="mono">{x.leido}</span> <small>{di('equipos.leidaDe', { hace: hace(l.ultima), fuente: fuente(l.fuente) })}</small></p>{/if}
      {#if x.mano}<p><span class="mono">{x.mano}</span> <small>{x.por ? di('equipos.escritaPor', { quien: x.por.quien, dia: fecha(x.por.cuando) }) : di('equipos.escritaMano')}</small></p>{/if}
      {#if x.leido && x.mano && x.leido !== x.mano}<p class="t-aviso"><Icono n="aviso" t={14} /> {di('equipos.noCoinciden')}</p>{/if}
      {#if x.k === 'version' && !x.leido}<p class="tenue"><Icono n="desconocido" t={14} /> {di('equipos.versionNoSeSabe')}{r.datos?.leidoNo ? `: ${r.datos.leidoNo}` : ''}</p>{/if}
    </dd></div>{/each}
    {#if l?.modelo}<div><dt>{di('equipos.modeloLeido')}</dt><dd><span class="mono">{l.modelo}</span></dd></div>{/if}
    {#if e.compra}<div><dt>{di('comun.compra')}</dt><dd>{dia(e.compra)}</dd></div>{/if}
    {#if e.garantia}{@const v = vence(e)}<div><dt>{di('comun.garantia')}</dt><dd><p class={v === 'pronto' ? 't-aviso' : ''}>{#if v}<Icono n={v === 'pronto' ? 'aviso' : 'reloj'} t={14} /> {/if}{dia(e.garantia)}{#if v && e.garantiaDias != null}, {diceGarantia(e.garantiaDias)}{/if}</p></dd></div>{/if}
    {#if e.etiquetas?.length}<div><dt>{di('equipos.etiquetas')}</dt><dd class="fila">{#each e.etiquetas as t, ti (ti)}<a class="chip" href="/equipos?{new URLSearchParams({ etiqueta: t })}">{t}</a>{/each}</dd></div>{/if}
    {#if docs.length}<div><dt>{di('equipos.documentos')}</dt><dd>{#each docs as d, i (i)}{@const u = d.tipo === 'enlace' ? enlace(d.valor) : null}<p class="doc"><b>{d.titulo}</b> {#if u}<a href={u.href} target="_blank" rel="noopener noreferrer">{u.host}{u.pathname === '/' ? '' : u.pathname}<span class="solo-lector"> ({di('equipos.abreAparte')})</span></a>{:else}<span>{d.valor}</span>{/if}</p>{/each}</dd></div>{/if}
  </dl>
  {#if l || r.datos?.datos.length}<details class="plegable" ontoggle={(ev) => { if (ev.currentTarget.open && !p.listo) void p.empezar(); }}>
    <summary>{di('equipos.historiaVersiones')}</summary>
    <ul>{#each p.datos as c (c.id)}<li><span><b>{Object.hasOwn(NOMBRE, c.campo) ? NOMBRE[c.campo]() : c.campo}</b> <s class="mono">{c.antes}</s> <Icono n="flecha" t={12} /> <span class="mono">{c.despues}</span></span><span class="tenue">{di('equipos.entreLecturas', { de: fechaLarga(c.cuando), a: fechaLarga(c.hasta) })}</span></li>{/each}</ul>
    <Pie {p} vacio={di('equipos.sinCambiosVersion')} />
  </details>{/if}
</section>

<style>
  h2 { margin: 0; } .cabeza { align-items: center; min-height: 2.4rem; margin-bottom: 0.6rem; } .datos { margin: 0 0 0.6rem; } .datos > div { display: grid; grid-template-columns: 9rem 1fr; gap: 1rem; padding: 0.65rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; overflow-wrap: anywhere; } dd p { margin: 0; } dd p :global(svg) { display: inline-block; vertical-align: -0.12em; } small { color: var(--t3); font-size: 0.82rem; }
  .doc { display: grid; padding: 0.2rem 0; } .doc b { font-weight: 500; } .doc span { white-space: pre-line; color: var(--t2); } .fila { gap: 0.4rem; } .chip { text-decoration: none; white-space: normal; } .chip:hover { border-color: var(--metal); color: var(--t1); }
  li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0.2rem 1rem; padding: 0.55rem 0; border-bottom: 1px solid var(--filo); font-size: 0.88rem; } li b { font-weight: 500; } s { color: var(--t3); }
  @media (max-width: 620px) { .datos > div { grid-template-columns: 7rem 1fr; } }
</style>
