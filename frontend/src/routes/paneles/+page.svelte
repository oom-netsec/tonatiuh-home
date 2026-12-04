<script lang="ts">
  // Los paneles y escenas de la cuenta: verlos, acomodarlos y guardarlos.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { Turnos } from '#lib/camaras/turnos.svelte';
  import { escena } from '#lib/estado/escena.svelte';
  import { rutaPanel, usarPaneles } from '#lib/estado/paneles';
  import { ui } from '#lib/estado/ui.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Menu from '#lib/componentes/Menu.svelte';
  import EditarEscena from '#lib/paneles/EditarEscena.svelte';
  import EditarPieza from '#lib/paneles/EditarPieza.svelte';
  import Ordenar from '#lib/paneles/Ordenar.svelte';
  import PiezaPanel from '#lib/paneles/PiezaPanel.svelte';
  import Rejilla from '#lib/paneles/Rejilla.svelte';
  import Tira from '#lib/paneles/Tira.svelte';
  import { incompleta, nombrePieza, nueva, TIPO, TIPOS, type Pieza } from '#lib/paneles/tipos';

  type Panel = E['Panel'];
  interface Borrador { nombre: string; piezas: Pieza[]; escena: E['Escena'] | null }
  const r = usarPaneles(), turnos = new Turnos(4);
  const id = $derived(page.url.searchParams.get('id')), panel = $derived(r.datos?.paneles.find((p) => p.id === id) ?? null);
  // Sin panel pedido, el primero.
  $effect(() => { const x = r.datos?.paneles; if (x?.length && !id) void goto(rutaPanel(x[0]!.id), { replaceState: true }); });

  let b = $state.raw<Borrador | null>(null), historia = $state.raw<Borrador[]>([]), base = $state.raw<Panel | null>(null), guardando = $state(false), error = $state('');
  let editada = $state.raw<Pieza | null>(null), abre = $state<'' | 'nuevo' | 'orden' | 'escena' | 'agregar'>(''), nombreNuevo = $state('');
  let choque = $state.raw<Panel | null>(null);
  const de = (p: Panel): Borrador => ({ nombre: p.nombre, piezas: p.piezas, escena: p.escena });
  const editando = $derived(!!b), cambiado = $derived(!!b && !!base && JSON.stringify(b) !== JSON.stringify(de(base)));
  const visto = $derived(b ?? (panel && de(panel)));
  function edita(p: Panel) { base = p; b = de(p); historia = []; error = ''; }
  const pon = (x: Borrador) => { if (b) historia = [...historia.slice(-49), b]; b = x; };
  const deshace = () => { const u = historia.at(-1); if (u) { b = u; historia = historia.slice(0, -1); } };
  const suelta = () => { b = null; base = null; historia = []; error = ''; };
  const deja = () => { if (!cambiado) return suelta(); ui.confirma = { titulo: di('paneles.sinGuardar'), texto: di('paneles.sinGuardarNota'), boton: di('paneles.descartar'), peligro: true, hacer: () => suelta() }; };
  beforeNavigate((n) => { if (!cambiado || !n.to || n.willUnload) return; const a = n.to.url; n.cancel(); ui.confirma = { titulo: di('paneles.sinGuardar'), texto: di('paneles.sinGuardarNota'), boton: di('paneles.descartar'), peligro: true, hacer: () => { suelta(); void goto(a); } }; });
  // Otro panel: se empieza de nuevo.
  $effect(() => { void id; untrack(() => { if (base && base.id !== id) suelta(); }); });
  // Lo guardó otra pantalla mientras se acomoda aquí.
  const otraGuardo = $derived(!!b && !!base && !!panel && panel.revision !== base.revision);

  async function guarda(revision = base?.revision) {
    if (!b || !base || revision === undefined || guardando) return;
    guardando = true;
    error = '';
    try {
      await pedir(api.PUT('/paneles/{panel}', { params: { path: { panel: base.id } }, body: { revision, nombre: b.nombre.trim() || base.nombre, piezas: b.piezas, escena: b.escena } }));
      choque = null;
      suelta();
      await r.cargar();
    } catch (f) {
      if (f instanceof Falla && f.codigo === 'revision' && f.detalle?.actual) choque = f.detalle.actual as Panel;
      else error = f instanceof Falla ? f.message : di('comun.algoFallo');
    } finally { guardando = false; }
  }
  /** Qué hizo la otra pantalla, para decidir. */
  const suyo = (c: Panel) => { const a = new Map((base?.piezas ?? []).map((p) => [p.id, JSON.stringify(p)])), n = new Set(c.piezas.map((p) => p.id)); return { mas: c.piezas.filter((p) => !a.has(p.id)), menos: (base?.piezas ?? []).filter((p) => !n.has(p.id)), otras: c.piezas.filter((p) => a.has(p.id) && a.get(p.id) !== JSON.stringify(p)) }; };
  const nombres = (l: Pieza[]) => l.map(nombrePieza).join(', ');

  async function crea(nombre: string, d: Partial<Borrador> = {}) {
    const p = await pedir(api.POST('/paneles', { body: { nombre, piezas: d.piezas ?? [], escena: d.escena ?? null } }));
    await r.cargar();
    await goto(rutaPanel(p.id));
    if (!d.piezas) { const x = r.datos?.paneles.find((y) => y.id === p.id); if (x) edita(x); }
  }
  async function nuevoPanel(ev: SubmitEvent) { ev.preventDefault(); const n = nombreNuevo.trim(); if (!n) return; if (await ui.intentar(() => crea(n))) { abre = ''; nombreNuevo = ''; } }
  const borra = (p: Panel) => (ui.confirma = { titulo: di('paneles.borrarPanel', { nombre: p.nombre }), texto: di('paneles.borrarNota'), boton: di('paneles.borrar'), peligro: true, hacer: async () => { await pedir(api.DELETE('/paneles/{panel}', { params: { path: { panel: p.id } } })); suelta(); await r.cargar(); await goto('/paneles', { replaceState: true }); } });
  const lleno = $derived((r.datos?.paneles.length ?? 0) >= (r.datos?.maximo.paneles ?? 12)), piezasLlenas = $derived((b?.piezas.length ?? 0) >= (r.datos?.maximo.piezas ?? 24));
  const opciones = $derived(panel ? [
    { id: 'nuevo', nombre: di('paneles.nuevo'), no: lleno ? di('paneles.tope', { n: r.datos!.maximo.paneles }) : null, hacer: () => (abre = 'nuevo') },
    { id: 'duplicar', nombre: di('paneles.duplicar'), no: lleno ? di('paneles.tope', { n: r.datos!.maximo.paneles }) : null, hacer: () => void ui.intentar(() => crea(di('paneles.copiaDe', { nombre: panel!.nombre }).slice(0, 40), { piezas: panel!.piezas, escena: panel!.escena })) },
    { id: 'orden', nombre: di('paneles.ordenar'), hacer: () => (abre = 'orden') },
    { id: 'borrar', nombre: di('paneles.borrar'), peligro: true, hacer: () => borra(panel!) },
  ] : []);
  // La escena vale mientras el panel está abierto.
  $effect(() => { const e = visto?.escena ?? null; untrack(() => { if (e) escena.poner(e); else escena.quitar(); }); return () => escena.quitar(); });
  const TEXTOS = { mover: (n: string) => di('paneles.mover', { nombre: n }), medir: (n: string) => di('paneles.medir', { nombre: n }), como: di('paneles.comoMover'), dice: (n: string, lugar: number, cuantas: number, ancho: number, alto: number) => di('paneles.dice', { nombre: n, lugar, de: cuantas, ancho, alto }), quitada: (n: string) => di('paneles.quitada', { nombre: n }) };
</script>

<Tira actual={id} />
<Cargar {r} forma="tarjetas">
  {#snippet children(d)}
    <div class="cab">
      {#if b && base}<label class="nom"><span class="solo-lector">{di('paneles.nombre')}</span><input class="campo" value={b.nombre} maxlength="40" oninput={(e) => b && (b = { ...b, nombre: e.currentTarget.value })} /></label>{:else}<h1>{panel?.nombre ?? di('comun.misPaneles')}</h1>{/if}
      <div class="fila">
        {#if b}
          <button class="boton chico" disabled={piezasLlenas} onclick={() => (abre = 'agregar')}><Icono n="mas" t={16} /> {di('paneles.agregar')}</button>
          <button class="boton chico" onclick={() => (abre = 'escena')}><Icono n="sol" t={16} /> {di('paneles.escena')}</button>
          <button class="boton chico icono" disabled={!historia.length} aria-label={di('paneles.deshacer')} title={di('paneles.deshacer')} onclick={deshace}><Icono n="deshacer" t={16} /></button>
          <button class="boton chico plano" onclick={deja}>{di('comun.cancelar')}</button>
          <button class="boton chico principal" disabled={guardando || b.piezas.some(incompleta) || !b.nombre.trim()} onclick={() => guarda()}><Icono n="guardar" t={16} /> {di('paneles.guardar')}</button>
        {:else if panel}<button class="boton chico" onclick={() => panel && edita(panel)}><Icono n="acomodar" t={16} /> {di('paneles.acomodar')}</button><Menu nombre={di('paneles.mas')} {opciones} />
        {:else}<button class="boton principal" onclick={() => (abre = 'nuevo')}><Icono n="mas" t={16} /> {di('paneles.nuevo')}</button>{/if}
      </div>
    </div>
    {#if error}<p class="t-aviso" role="alert">{error}</p>{/if}
    {#if otraGuardo}<p class="apunte" role="status"><Icono n="aviso" t={16} /> {di('paneles.otraGuardo')}</p>{/if}
    {#if !d.paneles.length}<p class="vacio">{di('paneles.ninguno')}</p>
    {:else if id && !panel}<p class="vacio">{di('paneles.noExiste')}</p>
    {:else if visto}
      {#if !visto.piezas.length}<p class="vacio">{di('paneles.vacio')}</p>{/if}
      <Rejilla piezas={visto.piezas} {editando} nombre={nombrePieza} textos={TEXTOS} alCambiar={(l) => b && pon({ ...b, piezas: l })}>
        {#snippet pieza(x)}<PiezaPanel p={x} {turnos} />{/snippet}
        {#snippet mandos(x)}<button type="button" class="boton chico icono" aria-label={di('paneles.editar', { nombre: nombrePieza(x) })} onclick={() => (editada = x)}><Icono n="lapiz" t={16} /></button><button type="button" class="boton chico icono" aria-label={di('paneles.quitar', { nombre: nombrePieza(x) })} onclick={() => b && pon({ ...b, piezas: b.piezas.filter((y) => y.id !== x.id) })}><Icono n="basura" t={16} /></button>{/snippet}
      </Rejilla>
    {/if}
  {/snippet}
</Cargar>

<Dialogo abierto={abre === 'nuevo'} titulo={di('paneles.nuevo')} alCerrar={() => (abre = '')}>
  <form onsubmit={nuevoPanel}><label class="etiqueta">{di('paneles.nombre')}<input class="campo" bind:value={nombreNuevo} maxlength="40" required autocomplete="off" /></label><div class="pie-dialogo"><button type="button" class="boton plano" onclick={() => (abre = '')}>{di('comun.cancelar')}</button><button class="boton principal" disabled={!nombreNuevo.trim()}>{di('paneles.crear')}</button></div></form>
</Dialogo>
<Dialogo abierto={abre === 'orden'} titulo={di('paneles.ordenar')} alCerrar={() => (abre = '')}>{#if r.datos}<Ordenar d={r.datos} alGuardar={() => r.cargar()} alCerrar={() => (abre = '')} />{/if}</Dialogo>
<Dialogo abierto={abre === 'escena' && !!b} titulo={di('paneles.escena')} alCerrar={() => (abre = '')}>{#if b}<EditarEscena escena={b.escena} alGuardar={(x) => { if (b) pon({ ...b, escena: x }); abre = ''; }} alCerrar={() => (abre = '')} />{/if}</Dialogo>
<Dialogo abierto={abre === 'agregar' && !!b} titulo={di('paneles.agregar')} alCerrar={() => (abre = '')}>
  <ul class="tipos">{#each TIPOS as t (t)}<li><button class="boton" onclick={() => { if (!b) return; const x = nueva(t); pon({ ...b, piezas: [...b.piezas, x] }); abre = ''; if (incompleta(x)) editada = x; }}><Icono n={TIPO[t].icono} t={18} /> {TIPO[t].nombre()}</button></li>{/each}</ul>
</Dialogo>
<Dialogo abierto={!!editada && !!b} titulo={editada ? nombrePieza(editada) : ''} alCerrar={() => (editada = null)}>{#if editada}{#key editada.id}<EditarPieza p={editada} alCerrar={() => (editada = null)} alGuardar={(x) => { if (b) pon({ ...b, piezas: b.piezas.map((y) => (y.id === x.id ? x : y)) }); editada = null; }} />{/key}{/if}</Dialogo>
<Dialogo abierto={!!choque} titulo={di('paneles.otraGuardo')} alCerrar={() => (choque = null)}>
  {#if choque}{@const s = suyo(choque)}
    <ul class="difs">{#if choque.nombre !== base?.nombre}<li>{di('paneles.difNombre', { nombre: choque.nombre })}</li>{/if}{#if s.mas.length}<li>{di('paneles.difMas', { cuales: nombres(s.mas) })}</li>{/if}{#if s.menos.length}<li>{di('paneles.difMenos', { cuales: nombres(s.menos) })}</li>{/if}{#if s.otras.length}<li>{di('paneles.difOtras', { cuales: nombres(s.otras) })}</li>{/if}{#if !s.mas.length && !s.menos.length && !s.otras.length && choque.nombre === base?.nombre}<li>{di('paneles.difOrden')}</li>{/if}</ul>
    <div class="pie-dialogo"><button class="boton plano" onclick={() => (choque = null)}>{di('comun.cancelar')}</button><button class="boton" onclick={async () => { choque = null; suelta(); await r.cargar(); }}>{di('paneles.quedarSuyo')}</button><button class="boton peligro" onclick={() => choque && guarda(choque.revision)}>{di('paneles.guardarMio')}</button></div>
  {/if}
</Dialogo>

<style>
  .cab { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem 1.4rem; padding: 1.1rem 0; } h1 { margin: 0; font-size: 1.7rem; font-weight: 300; } .nom .campo { font-size: 1.2rem; min-width: min(20rem, 70vw); }
  .tipos { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: 0.6rem; } .tipos .boton { width: 100%; justify-content: flex-start; } .difs { margin: 0 0 1rem; display: grid; gap: 0.3rem; }
</style>
