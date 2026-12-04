<script lang="ts">
  import { valor } from '#lib/idioma/valores';
  import { di } from '#lib/idioma/idioma.svelte';
  import '#gen/flow.css';
  import { untrack } from 'svelte';
  import { SvelteFlow, Background, BackgroundVariant, ConnectionMode, useSvelteFlow, type Connection, type Edge, type Node } from '@xyflow/svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { tipo as nombreTipo } from '#lib/formato';
  import { usarCatalogos } from '#lib/estado/lecturas';
  import AltaRapida from './AltaRapida.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Cable from './Cable.svelte';
  import NodoEquipo from './NodoEquipo.svelte';
  import NodoGrupo from './NodoGrupo.svelte';
  import { acomodar } from './acomodar';
  import { trazarRutas } from './rutas';
  import { ALTO, ANCHO, AUTO, comparar, grupoDe, Historial, igual, juntar, rejilla, uuid7, type Borrador, type Cambio } from './diagrama';

  const cat = usarCatalogos();
  let { diagrama, equipos, porAprobar, recargar }: { diagrama: E['Diagrama']; equipos: E['Equipo'][]; porAprobar: E['PorAprobar'][]; recargar: () => Promise<void> } = $props();
  const flujo = useSvelteFlow();
  const edita = $derived(sesion.puede('guardarDiagrama') && !nivel.pared);
  const PAD = { top: '24px', bottom: '34px', left: '34px', right: '34px' } as const;
  const tipos = { equipo: NodoEquipo, grupo: NodoGrupo }, tiposCable = { cable: Cable };
  const deServidor = (d: E['Diagrama']): Borrador => ({ nodos: d.nodos, grupos: d.grupos.filter((g) => !g.automatico && g.id !== AUTO), enlaces: d.enlaces });
  /** «Dispositivos comunes» (1.20): lo llena el núcleo y se pinta aparte; no se guarda. */
  const autoDe = (d: E['Diagrama']) => d.grupos.find((g) => g.automatico || g.id === AUTO) ?? null;
  let auto = $state.raw<E['Grupo'] | null>(untrack(() => autoDe(diagrama)));

  let base = $state.raw<Borrador>(untrack(() => deServidor(diagrama)));
  let revision = $state(untrack(() => diagrama.revision));
  let h = new Historial<Borrador>(untrack(() => base));
  let actual = $state.raw<Borrador>(untrack(() => base));
  let hayAntes = $state(false), hayDespues = $state(false), ocupado = $state(false);
  let nodes = $state.raw<Node[]>([]), edges = $state.raw<Edge[]>([]);
  const sucio = $derived(!igual(actual, base));
  const porId = $derived(new Map(equipos.map((e) => [e.id, e])));
  const estadoDe = (id: string) => vivo.estados.get(id) ?? porId.get(id)?.estado ?? 'desconocido';

  // Solo se recalculan al soltar: dependen del borrador, no de los estados en vivo.
  /** «Dispositivos comunes» (1.20) en su rejilla. Si el borrador baja más (Acomodar, un arrastre), el grupo baja con él para no quedar encimado; al guardar, el núcleo lo vuelve a poner. */
  const comunes = $derived.by(() => {
    if (!auto) return { au: null, enAuto: [] as string[], r: null };
    const fondo = Math.max(...actual.nodos.map((n) => n.y + ALTO), ...actual.grupos.map((x) => x.y + x.alto)) + 60, au = { ...auto, y: Math.max(auto.y, fondo) };
    const enAuto = (au.equipos ?? []).filter((id) => !actual.nodos.some((n) => n.equipo === id));
    return { au, enAuto, r: rejilla({ ...au, equipos: enAuto }) };
  });
  // Las rutas cuentan también con las tarjetas del automático: sus enlaces no las cruzan.
  const rutas = $derived(trazarRutas([...actual.nodos, ...(comunes.r?.posiciones.map((p) => ({ ...p, grupo: AUTO })) ?? [])], actual.enlaces));

  let elegir: string | null = null; // lo recién creado queda elegido en cuanto se pinta
  /** Del borrador a lo que pinta Svelte Flow. Conserva lo elegido. */
  function pintar() {
    const solo = elegir ? new Set([elegir]) : null, elegidos = solo ?? new Set(nodes.filter((n) => n.selected).map((n) => n.id)), eleg = solo ?? new Set(edges.filter((e) => e.selected).map((e) => e.id));
    elegir = null;
    const g = new Map(actual.grupos.map((x) => [x.id, x])), pos = new Map(actual.nodos.map((n) => [n.equipo, n]));
    const { au, enAuto, r } = comunes;
    nodes = [
      ...(au && r ? [{ id: au.id, type: 'grupo', position: { x: au.x, y: au.y }, width: au.ancho, height: r.alto, zIndex: -1, draggable: false, deletable: false, selected: elegidos.has(au.id), ariaLabel: di('red.grupo2', { titulo: au.titulo }), data: { titulo: au.titulo, color: au.color, edita: false, alMedir: leer } }] : []),
      ...(au && r ? r.posiciones.map((q) => { const e = porId.get(q.equipo); return { id: q.equipo, type: 'equipo', parentId: au.id, position: { x: q.x - au.x, y: q.y - au.y }, deletable: false, selected: elegidos.has(q.equipo), width: ANCHO, height: ALTO, ariaLabel: e?.nombre ?? di('red.equipo'), data: { equipo: e ?? null, estado: estadoDe(q.equipo) } }; }) : []),
      ...actual.grupos.map((x) => ({ id: x.id, type: 'grupo', position: { x: x.x, y: x.y }, width: x.ancho, height: x.alto, zIndex: -1, selected: elegidos.has(x.id), ariaLabel: di('red.grupo2', { titulo: x.titulo }), data: { titulo: x.titulo, color: x.color, edita, alMedir: leer } })),
      ...actual.nodos.map((n) => {
        const p = n.grupo ? g.get(n.grupo) : undefined, e = porId.get(n.equipo);
        return { id: n.equipo, type: 'equipo', parentId: p?.id, position: { x: n.x - (p?.x ?? 0), y: n.y - (p?.y ?? 0) }, selected: elegidos.has(n.equipo), width: ANCHO, height: ALTO, ariaLabel: e?.nombre ?? di('red.equipo'), data: { equipo: e ?? null, estado: estadoDe(n.equipo) } };
      }),
    ];
    edges = actual.enlaces.flatMap((l) => {
      const hay = (id: string) => pos.has(id) || enAuto.includes(id); // 1.20: los del automático también traen sus enlaces
      if (!hay(l.a.equipo) || !hay(l.b.equipo)) return [];
      const ruta = rutas.get(l.id);
      return [{ id: l.id, type: 'cable', source: l.a.equipo, target: l.b.equipo, sourceHandle: ruta?.de ?? 'bottom', targetHandle: ruta?.a ?? 'top', selected: eleg.has(l.id), ariaLabel: di('red.enlace2', { nombre: porId.get(l.a.equipo)?.nombre, nombre2: porId.get(l.b.equipo)?.nombre }), data: { tipo: l.tipo, mbps: l.mbps, puerto: l.b.puerto ?? l.a.puerto, puntos: ruta?.puntos ?? null, nuevo: !base.enlaces.some((x) => x.id === l.id) } }];
    });
  }
  // Repinta con lo del inventario y los estados en vivo, sin tocar el borrador.
  $effect(() => { void porId; void edita; void [...vivo.estados]; void actual; untrack(pintar); });
  // Si llega una versión nueva y no hay borrador, se adopta sola.
  $effect(() => { const d = diagrama; untrack(() => { if (d.revision !== revision && !sucio && !ocupado) adoptar(d); else if (!sucio && !ocupado && !igual(d.enlaces, base.enlaces)) adoptar(d); }); });

  function adoptar(d: E['Diagrama'], borrador?: Borrador) {
    base = deServidor(d);
    auto = autoDe(d);
    revision = d.revision;
    h = new Historial<Borrador>(base);
    if (borrador) h.poner(borrador);
    sinc();
  }
  function sinc() { actual = h.actual; hayAntes = h.hayAntes; hayDespues = h.hayDespues; }
  function poner(b: Borrador) { if (!igual(b, actual)) { h.poner(b); sinc(); } else pintar(); }
  const deshacer = () => { h.deshacer(); sinc(); };
  const rehacer = () => { h.rehacer(); sinc(); };

  /** De lo pintado al borrador: posiciones absolutas y a qué grupo cayó cada quien. */
  function leer() {
    const abs = (n: Node) => { const p = n.parentId ? nodes.find((x) => x.id === n.parentId) : undefined; return { x: Math.round(n.position.x + (p?.position.x ?? 0)), y: Math.round(n.position.y + (p?.position.y ?? 0)) }; };
    const grupos = actual.grupos.flatMap((g) => { const n = nodes.find((x) => x.id === g.id); return n ? [{ ...g, x: Math.round(n.position.x), y: Math.round(n.position.y), ancho: Math.round(n.width ?? n.measured?.width ?? g.ancho), alto: Math.round(n.height ?? n.measured?.height ?? g.alto) }] : []; });
    const g0 = nodes.find((x) => x.id === AUTO), dentro = (q: { x: number; y: number }) => !!g0 && q.x + ANCHO / 2 >= g0.position.x && q.x + ANCHO / 2 <= g0.position.x + (g0.width ?? 0) && q.y + ALTO / 2 >= g0.position.y && q.y + ALTO / 2 <= g0.position.y + (g0.height ?? 0);
    // Soltar uno en «Dispositivos comunes» lo manda ahí: el núcleo quita su Nodo si cabe, o contesta 400 (solo_comunes).
    const nodos = actual.nodos.flatMap((m) => { const n = nodes.find((x) => x.id === m.equipo); if (!n) return []; const q = abs(n); return [{ ...m, ...q, grupo: dentro(q) ? AUTO : grupoDe(q.x, q.y, grupos) }]; });
    for (const n of nodes) if (n.parentId === AUTO && !nodos.some((m) => m.equipo === n.id)) { const q = abs(n); if (!dentro(q)) nodos.push({ equipo: n.id, ...q, grupo: grupoDe(q.x, q.y, grupos) }); } // arrastrado fuera: se queda donde cayó
    const hay = new Set(nodos.map((n) => n.equipo));
    const enlaces = actual.enlaces.filter((l) => edges.some((e) => e.id === l.id) || !hay.has(l.a.equipo) || !hay.has(l.b.equipo));
    poner({ nodos, grupos, enlaces });
  }

  function conectar(c: Connection) {
    if (!c.source || !c.target || c.source === c.target) return;
    if (actual.enlaces.some((l) => [l.a.equipo, l.b.equipo].sort().join() === [c.source, c.target].sort().join())) { ui.avisar(di('red.esosDosEstanEnlazados')); return; }
    const id = uuid7();
    elegir = id;
    poner({ ...actual, enlaces: [...actual.enlaces, { id, a: { equipo: c.source, puerto: null }, b: { equipo: c.target, puerto: null }, tipo: 'cable', origen: 'manual', mbps: null }] });
  }

  const elegidos = $derived(nodes.filter((n) => n.selected));
  const nodoSel = $derived(elegidos.length === 1 ? elegidos[0]! : null);
  const equipoSel = $derived(nodoSel?.type === 'equipo' ? (porId.get(nodoSel.id) ?? null) : null);
  const grupoSel = $derived(nodoSel?.type === 'grupo' ? (actual.grupos.find((g) => g.id === nodoSel.id) ?? null) : null);
  const autoSel = $derived(nodoSel?.type === 'grupo' && nodoSel.id === auto?.id ? auto : null);
  const enlaceSel = $derived.by(() => { const e = edges.find((x) => x.selected); return e ? (actual.enlaces.find((l) => l.id === e.id) ?? null) : null; });
  const COLORES = ['#E8C766', '#B88A2B', '#F4EFE4', '#918B7E'];

  function agrupar() {
    const ns = actual.nodos.filter((n) => elegidos.some((x) => x.id === n.equipo));
    if (ns.length < 2) return;
    const x = Math.min(...ns.map((n) => n.x)) - 34, y = Math.min(...ns.map((n) => n.y)) - 64;
    const g: E['Grupo'] = { id: uuid7(), titulo: di('red.grupoNuevo'), color: COLORES[1]!, x, y, ancho: Math.max(...ns.map((n) => n.x)) + ANCHO + 34 - x, alto: Math.max(...ns.map((n) => n.y)) + ALTO + 34 - y };
    elegir = g.id;
    poner({ ...actual, grupos: [...actual.grupos, g], nodos: actual.nodos.map((n) => (ns.includes(n) ? { ...n, grupo: g.id } : n)) });
  }
  function alinear() {
    const ids = new Set(elegidos.map((n) => n.id)), ns = actual.nodos.filter((n) => ids.has(n.equipo));
    if (ns.length < 2) return;
    const med = (k: 'x' | 'y') => Math.round(ns.reduce((s, n) => s + n[k], 0) / ns.length);
    const rango = (k: 'x' | 'y') => Math.max(...ns.map((n) => n[k])) - Math.min(...ns.map((n) => n[k]));
    const eje = rango('x') < rango('y') ? 'x' : 'y', v = med(eje);
    poner({ ...actual, nodos: actual.nodos.map((n) => (ids.has(n.equipo) ? { ...n, [eje]: v, grupo: grupoDe(eje === 'x' ? v : n.x, eje === 'y' ? v : n.y, actual.grupos) } : n)) });
  }
  async function ordenar() {
    ocupado = true;
    try { poner(await acomodar(actual)); setTimeout(encuadrar, 60); } catch { ui.avisar(di('red.pudoAcomodar'), true); } finally { ocupado = false; }
  }
  const encuadrar = () => void flujo.fitView({ padding: PAD, minZoom: 0.2, duration: nivel.sinMovimiento ? 0 : 700 });
  const cambiaEnlace = (c: Partial<E['Enlace']>) => enlaceSel && poner({ ...actual, enlaces: actual.enlaces.map((l) => (l.id === enlaceSel.id ? { ...l, ...c } : l)) });
  const cambiaGrupo = (c: Partial<E['Grupo']>) => grupoSel && poner({ ...actual, grupos: actual.grupos.map((g) => (g.id === grupoSel.id ? { ...g, ...c } : g)) });
  async function cambiaIcono(icono: string) {
    const e = equipoSel;
    if (!e) return;
    await ui.intentar(async () => { await pedir(api.PATCH('/equipos/{equipo}', { params: { path: { equipo: e.id } }, body: { revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, icono } } })); refrescar('inventario'); });
  }

  // Si el cajón le quita sitio al lienzo (iPad vertical, teléfono), se vuelve a encuadrar.
  let antes = 0;
  function cambiaAlto(h: number) { if (antes && Math.abs(h - antes) > 60) encuadrar(); antes = h; }

  // Lo que aún no está en el diagrama
  const fuera = $derived(equipos.filter((e) => e.etapa !== 'retirado' && !actual.nodos.some((n) => n.equipo === e.id) && !(auto?.equipos ?? []).includes(e.id)));
  let alta = $state.raw<{ mac: E['PorAprobar']; x: number; y: number } | null>(null), cajon = $state(false), lienzo = $state<HTMLElement>();
  function pon(equipo: string, x: number, y: number) { poner({ ...actual, nodos: [...actual.nodos, { equipo, x: Math.round(x), y: Math.round(y), grupo: grupoDe(x, y, actual.grupos) }] }); }
  const centro = () => { const r = lienzo!.getBoundingClientRect(), p = flujo.screenToFlowPosition({ x: r.left + r.width / 2, y: r.top + r.height / 2 }); return { x: p.x - ANCHO / 2, y: p.y - ALTO / 2 }; };
  function suelta(e: DragEvent) {
    const t = e.dataTransfer?.getData('text/plain') ?? '';
    if (!edita || !t.startsWith('tonatiuh:')) return;
    e.preventDefault();
    const p = flujo.screenToFlowPosition({ x: e.clientX, y: e.clientY }), [, clase, id] = /^tonatiuh:(\w+):(.+)$/.exec(t) ?? [];
    if (clase === 'equipo' && fuera.some((x) => x.id === id)) pon(id!, p.x - ANCHO / 2, p.y - ALTO / 2);
    const mac = porAprobar.find((x) => x.mac === id);
    if (clase === 'mac' && mac) alta = { mac, x: p.x - ANCHO / 2, y: p.y - ALTO / 2 };
  }
  const arrastra = (t: string) => (e: DragEvent) => { e.dataTransfer?.setData('text/plain', `tonatiuh:${t}`); };

  // Guardar: primero el diagrama (ahí se sabe si alguien ganó), luego los enlaces.
  let choque = $state.raw<{ suyo: E['Diagrama']; cambios: Cambio[] } | null>(null);
  async function guardar() {
    if (!sucio || ocupado) return;
    ocupado = true;
    try {
      const d = await pedir(api.PUT('/red/diagramas/{diagrama}', { params: { path: { diagrama: diagrama.id } }, body: { revision, nodos: actual.nodos, grupos: actual.grupos } }));
      const viejos = new Map(base.enlaces.map((l) => [l.id, l])), cuerpo = (l: E['Enlace']) => ({ a: l.a, b: l.b, tipo: l.tipo });
      const creados = new Map<string, E['Enlace']>();
      let hecho = [...base.enlaces]; // los enlaces como van quedando en el núcleo, por si ni siquiera se puede volver a leer
      // Si releer falla, vale lo que contestó el PUT (su revisión) con los enlaces que sí entraron: el siguiente guardado no choca contra uno mismo.
      const releer = () => pedir(api.GET('/red/diagramas/{diagrama}', { params: { path: { diagrama: d.id } } })).catch(() => ({ ...d, enlaces: hecho }));
      try {
        for (const l of actual.enlaces) {
          const v = viejos.get(l.id);
          if (!v) { const n = await pedir(api.POST('/red/enlaces', { body: cuerpo(l) })); creados.set(l.id, n); hecho = [...hecho, n]; }
          else if (!igual(cuerpo(v), cuerpo(l))) { await pedir(api.PATCH('/red/enlaces/{enlace}', { params: { path: { enlace: l.id } }, body: cuerpo(l) })); hecho = hecho.map((x) => (x.id === l.id ? { ...x, ...cuerpo(l) } : x)); }
        }
        for (const v of base.enlaces) if (!actual.enlaces.some((l) => l.id === v.id)) { await pedir(api.DELETE('/red/enlaces/{enlace}', { params: { path: { enlace: v.id } } })); hecho = hecho.filter((x) => x.id !== v.id); }
      } catch (f) {
        // No es atómico (el contrato guarda los enlaces aparte): lo que sí entró queda como base, con el id que le dio el núcleo, y lo que falta sigue en el borrador.
        adoptar(await releer(), { ...actual, enlaces: actual.enlaces.map((l) => creados.get(l.id) ?? l) });
        throw f;
      }
      const final = await releer();
      adoptar(final);
      void recargar();
      ui.avisar(di('red.diagramaGuardado'));
    } catch (f) {
      if (f instanceof Falla && f.estado === 409) {
        try {
          const suyo = await pedir(api.GET('/red/diagramas/{diagrama}', { params: { path: { diagrama: diagrama.id } } }));
          choque = { suyo, cambios: comparar(base, actual, deServidor(suyo)) };
        } catch (g) { ui.fallo(g); }
      } else {
        // 400 solo_comunes: lo que se soltó en «Dispositivos comunes» y no cabe ahí regresa a donde estaba
        if (f instanceof Falla && (f.codigo === 'solo_comunes' || f.clave === 'error.diagrama.solo_comunes')) /* la clave, de respaldo mientras el núcleo diga «nodos» */ poner({ ...actual, nodos: actual.nodos.flatMap((n) => (n.grupo !== AUTO ? [n] : base.nodos.filter((m) => m.equipo === n.equipo))) });
        ui.fallo(f);
      }
    } finally { ocupado = false; }
  }
  const quedarme = () => { if (choque) adoptar(choque.suyo); choque = null; };
  const encima = () => { if (choque) { adoptar(choque.suyo, juntar(base, actual, deServidor(choque.suyo))); ui.avisar(di('red.tuyoQuedoEncimaRevisalo')); } choque = null; };
  const punta = (p: E['Enlace']['a']) => `${porId.get(p.equipo)?.nombre ?? di('red.equipo')}${p.puerto ? ` (${p.puerto})` : ''}`;
  const dicho = (c: Cambio, v: Cambio['base']) => { if (!v) return di('red.esta'); if ('tipo' in v) return [punta(v.a), punta(v.b), di(v.tipo === 'cable' ? 'red.cable' : v.tipo === 'wifi' ? 'red.wiFi' : 'red.logico'), v.mbps ? `${v.mbps} Mb/s` : ''].filter(Boolean).join(' · '); if ('equipo' in v) { const g = [...actual.grupos, ...base.grupos].find((x) => x.id === v.grupo)?.titulo; return di('red.posicion', { x: Math.round(v.x), y: Math.round(v.y), grupo: g ? di('red.enGrupo', { g }) : '' }); } return `«${v.titulo}», ${Math.round(v.ancho)} × ${Math.round(v.alto)}`; };
  const quien = (c: Cambio) => { const v = c.mio ?? c.suyo ?? c.base; return c.tipo === 'nodo' ? (porId.get(c.id)?.nombre ?? di('red.equipo')) : c.tipo === 'enlace' ? di('red.enlaceEntre', { a: porId.get((v as E['Enlace']).a.equipo)?.nombre ?? '', b: porId.get((v as E['Enlace']).b.equipo)?.nombre ?? '' }) : di('red.grupo2', { titulo: (v as E['Grupo']).titulo }); };

  let saliendo = false;
  beforeNavigate((nav) => {
    if (!sucio || saliendo) return;
    nav.cancel();
    const a = nav.to?.url;
    if (nav.type !== 'leave' && a) ui.confirma = { titulo: di('red.hayBorradorSinGuardar'), texto: di('red.salesPierdeMovisteDesde'), boton: di('red.salirSinGuardar'), peligro: true, hacer: () => { saliendo = true; void goto(a.pathname + a.search); } };
  });
  function tecla(e: KeyboardEvent) {
    if (!edita || (e.target as HTMLElement).closest('input, select, textarea, dialog') || !(e.ctrlKey || e.metaKey)) return;
    const k = e.key.toLowerCase();
    if (k === 'z') { e.preventDefault(); if (e.shiftKey) rehacer(); else deshacer(); }
    else if (k === 'y') { e.preventDefault(); rehacer(); }
    else if (k === 's') { e.preventDefault(); void guardar(); }
  }
</script>

<svelte:window onkeydown={tecla} />

<div class="editor">
  <div class="mandos">
    {#if edita}
      <div class="grupo-b" role="group" aria-label={di('red.historial')}>
        <button class="boton icono chico" aria-label={di('red.deshacerCtrlZ')} title={di('red.deshacer')} disabled={!hayAntes} onclick={deshacer}><Icono n="deshacer" t={18} /></button>
        <button class="boton icono chico" aria-label={di('red.rehacerCtrlMayusZ')} title={di('red.rehacer')} disabled={!hayDespues} onclick={rehacer}><Icono n="rehacer" t={18} /></button>
      </div>
      <div class="grupo-b" role="group" aria-label={di('red.acomodo')}>
        <button class="boton chico" disabled={ocupado} onclick={ordenar}><Icono n="acomodar" t={18} /><span>{di('red.acomodar')}</span></button>
        <button class="boton chico" disabled={elegidos.length < 2} onclick={agrupar}><Icono n="grupo" t={18} /><span>{di('red.agrupar')}</span></button>
        <button class="boton chico" disabled={elegidos.length < 2} onclick={alinear}><Icono n="alinear" t={18} /><span>{di('red.alinear')}</span></button>
        <button class="boton chico" aria-expanded={cajon} onclick={() => (cajon = !cajon)}><Icono n="mas" t={18} /><span>{di('red.poner', { cuantos: fuera.length + porAprobar.length ? ` (${fuera.length + porAprobar.length})` : '' })}</span></button>
      </div>
    {/if}
    <button class="boton icono chico" aria-label={di('red.verTodo')} title={di('red.verTodo')} onclick={encuadrar}><Icono n="encuadrar" t={18} /></button>
    {#if edita}
      <button class="boton chico principal" disabled={!sucio || ocupado} onclick={guardar}><Icono n="guardar" t={18} /><span>{ocupado ? di('red.momento') : sucio ? di('red.guardarBorrador') : di('red.guardado')}</span></button>
    {:else}<span class="chip"><Icono n="ojo" t={16} /> {di('red.soloLectura')}</span>{/if}
  </div>
  <div class="cuerpo">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="lienzo" bind:this={lienzo} bind:clientHeight={null, cambiaAlto} ondragover={(e) => { if (edita) e.preventDefault(); }} ondrop={suelta}>
    <SvelteFlow bind:nodes bind:edges nodeTypes={tipos} edgeTypes={tiposCable} fitView fitViewOptions={{ padding: PAD, minZoom: 0.44 }} minZoom={0.2} maxZoom={2} snapGrid={[10, 10]} connectionMode={ConnectionMode.Loose} connectionRadius={34}
      nodesDraggable={edita} nodesConnectable={edita} elementsSelectable deleteKey={edita ? ['Delete', 'Backspace'] : null} zIndexMode="manual" elevateNodesOnSelect={false}
      onnodedragstop={leer} onselectiondragstop={leer} ondelete={leer} onconnect={conectar} forceColorMode="dark"
      ariaLabelConfig={{ 'node.a11yDescription.default': di('red.enterEspacioElegirloElegido'), 'edge.a11yDescription.default': di('red.enterEspacioElegirEnlace'), 'handle.ariaLabel': di('red.conector') }}>
      <Background variant={BackgroundVariant.Dots} gap={40} size={1.2} />
    </SvelteFlow>
  </div>

  {#if edita && cajon}
    <aside class="cajon" aria-label={di('red.equiposEstanDiagrama')}>
      <div class="fila entre"><h3>{di('red.fueraDiagrama')}</h3><button class="boton plano icono chico" aria-label={di('red.cerrar')} onclick={() => (cajon = false)}><Icono n="cerrar" t={18} /></button></div>
      <p class="tenue">{di('red.arrastralosLienzoTocaPoner')}</p>
      <ul>
        {#each porAprobar as m (m.mac)}
          <li draggable="true" ondragstart={arrastra(`mac:${m.mac}`)}><Icono n="equipo" /><span class="crece">{m.fabricante || di('red.sinFabricante')}<small class="mono">{m.mac}</small></span><button class="boton chico" onclick={() => (alta = { mac: m, ...centro() })}>{di('red.aprobar')}</button></li>
        {/each}
        {#each fuera as e (e.id)}
          <li draggable="true" ondragstart={arrastra(`equipo:${e.id}`)}><Icono n={e.icono} /><span class="crece">{e.nombre}<small>{nombreTipo(e.tipo)}</small></span><button class="boton chico" onclick={() => { const c = centro(); pon(e.id, c.x, c.y); }}>{di('red.poner2')}</button></li>
        {:else}{#if !porAprobar.length}<li class="tenue">{di('red.todosEquiposEstanDiagrama')}</li>{/if}{/each}
      </ul>
    </aside>
  {:else if equipoSel || grupoSel || enlaceSel || autoSel}
    <aside class="cajon der-c" aria-label={di('red.elegido')}>
      {#if equipoSel}
        <h3>{equipoSel.nombre}</h3>
        <p class="tenue">{nombreTipo(equipoSel.tipo)} · {equipoSel.interfaces[0]?.donde ?? di('red.sinConexionConocida')}</p>
        {#if edita}
          <p class="rotulo">{di('red.icono')}</p>
          <div class="iconos">{#each cat.datos?.iconos ?? [] as k (k)}<button class="boton icono chico" aria-label={nombreTipo(k)} aria-pressed={equipoSel.icono === k} onclick={() => cambiaIcono(k)}><Icono n={k} t={18} /></button>{/each}</div>
        {/if}
        <a class="boton" href="/equipos/{equipoSel.id}">{di('red.abrirExpediente2')}</a>
        {#if edita}<button class="boton peligro" onclick={() => { const id = equipoSel.id; poner({ ...actual, nodos: actual.nodos.filter((n) => n.equipo !== id) }); }}>{di('red.quitarDiagrama')}</button><p class="nota">{di('red.retiraInventario')}</p>{/if}
      {:else if autoSel}
        <h3>{autoSel.titulo}</h3>
        <p class="nota">{di('red.grupoAutomatico')}</p>
      {:else if grupoSel}
        <h3>{di('red.grupo')}</h3>
        {#if edita}
          <label class="etiqueta">{di('red.titulo')} <input class="campo" value={grupoSel.titulo} maxlength="60" onchange={(e) => cambiaGrupo({ titulo: e.currentTarget.value })} /></label>
          <p class="rotulo">{di('red.colorFilo')}</p>
          <div class="iconos">{#each COLORES as c (c)}<button class="boton icono chico" aria-label={di('red.color', { c })} aria-pressed={grupoSel.color === c} onclick={() => cambiaGrupo({ color: c })}><i class="muestra" style:background={c}></i></button>{/each}</div>
          <button class="boton peligro" onclick={() => { const id = grupoSel.id; poner({ ...actual, grupos: actual.grupos.filter((g) => g.id !== id), nodos: actual.nodos.map((n) => (n.grupo === id ? { ...n, grupo: null } : n)) }); }}>{di('red.desagrupar')}</button>
        {:else}<p>{grupoSel.titulo}</p>{/if}
      {:else if enlaceSel}
        <h3>{di('red.enlace')}</h3>
        <p class="tenue">{di('red.con', { nombre: porId.get(enlaceSel.a.equipo)?.nombre, nombre2: porId.get(enlaceSel.b.equipo)?.nombre })}</p>
        {#if edita}
          <label class="etiqueta">{di('red.tipo')} <select class="campo" value={enlaceSel.tipo} onchange={(e) => cambiaEnlace({ tipo: e.currentTarget.value as E['Enlace']['tipo'] })}><option value="cable">{di('red.cable')}</option><option value="wifi">{di('red.wiFi')}</option><option value="logico">{di('red.logico')}</option></select></label>
          <label class="etiqueta">{di('red.puerto', { nombre: porId.get(enlaceSel.a.equipo)?.nombre })} <input class="campo" value={enlaceSel.a.puerto ?? ''} onchange={(e) => cambiaEnlace({ a: { ...enlaceSel.a, puerto: e.currentTarget.value.trim() || null } })} /></label>
          <label class="etiqueta">{di('red.puerto', { nombre: porId.get(enlaceSel.b.equipo)?.nombre })} <input class="campo" value={enlaceSel.b.puerto ?? ''} onchange={(e) => cambiaEnlace({ b: { ...enlaceSel.b, puerto: e.currentTarget.value.trim() || null } })} /></label>
          <button class="boton peligro" onclick={() => { const id = enlaceSel.id; poner({ ...actual, enlaces: actual.enlaces.filter((l) => l.id !== id) }); }}>{di('red.quitarEnlace')}</button>
        {:else}<p>{enlaceSel.tipo === 'wifi' ? di('red.wiFi') : valor(enlaceSel.tipo)}{enlaceSel.mbps ? di('red.aMbS', { mbps: enlaceSel.mbps }) : ''}</p>{/if}
      {/if}
    </aside>
  {:else}
    <aside class="cajon vacia" aria-label={di('red.elegido')}>
      <p class="tenue">{edita ? di('red.eligeTarjetaEnlaceGrupo') : di('red.eligeTarjetaEnlaceVerlo')}</p>
      <dl class="cuenta"><div><dt>{di('red.diagrama')}</dt><dd>{actual.nodos.length}</dd></div><div><dt>{di('red.enlaces')}</dt><dd>{actual.enlaces.length}</dd></div><div><dt>{di('red.grupos')}</dt><dd>{actual.grupos.length}</dd></div></dl>
    </aside>
  {/if}
  </div>
</div>

{#if alta}<AltaRapida mac={alta.mac} alCerrar={() => (alta = null)} alCrear={(e) => { const a = alta!; alta = null; refrescar('inventario'); pon(e.id, a.x, a.y); }} />{/if}

<Dialogo abierto={!!choque} titulo={di('red.alguienGuardoAntesTu')} ancho="54rem" alCerrar={() => (choque = null)}>
  <p class="tenue">{di('red.versionRevisionEstaServidor', { revision: choque?.suyo.revision })}</p>
  <div class="tabla-caja choque">
    <table class="tabla fichas">
      <thead><tr><th>{di('red.que')}</th><th>{di('red.tuyo')}</th><th>{di('red.guardado2')}</th><th>{di('red.junta')}</th></tr></thead>
      <tbody>
        {#each choque?.cambios ?? [] as c (c.tipo + c.id)}
          <tr><td class="principal">{quien(c)}</td><td data-e={di('red.tuyo')}>{igual(c.base, c.mio) ? di('red.igual') : dicho(c, c.mio)}</td><td data-e={di('red.guardado2')}>{igual(c.base, c.suyo) ? di('red.igual') : dicho(c, c.suyo)}</td><td data-e={di('red.junta')}>{#if c.choca}<span class="t-aviso">{di('red.chocaQuedaTuyo')}</span>{:else}{igual(c.base, c.mio) ? di('red.guardado3') : di('red.tuyo2')}{/if}</td></tr>
        {:else}<tr><td colspan="4" class="tenue">{di('red.soloCambioNumeroRevision')}</td></tr>{/each}
      </tbody>
    </table>
  </div>
  <div class="pie-dialogo">
    <button class="boton plano" onclick={() => (choque = null)}>{di('red.seguirEditando')}</button>
    <button class="boton" onclick={quedarme}>{di('red.quedarmeGuardado')}</button>
    <button class="boton principal" onclick={encima}>{di('red.ponerMioEncima', { cuantos: di('red.cambios', { n: choque?.cambios.filter((c) => !igual(c.base, c.mio)).length ?? 0 }) })}</button>
  </div>
</Dialogo>

<style>
  .editor { display: grid; grid-template-rows: auto minmax(0, 1fr); height: max(30rem, calc(100dvh - 15.6rem)); margin: calc(clamp(1.2rem, 2.4vh, 2rem) * -1) calc(var(--margen) * -1) -3rem; overflow: hidden; }
  .cuerpo { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; min-height: 0; border-top: 1px solid var(--filo); }
  .lienzo { position: relative; min-height: 0; background: radial-gradient(ellipse at 50% 30%, #100f0e, var(--fondo) 70%); }
  .lienzo :global(.svelte-flow) { --xy-background-color: transparent; --xy-background-pattern-color: #26221a; --xy-handle-background-color: #0c0c0f; --xy-handle-border-color: var(--hondo); --xy-edge-stroke: var(--hondo); --xy-connectionline-stroke: var(--luz); --xy-selection-background-color: var(--velo); --xy-selection-border: 1px solid var(--metal); --xy-attribution-background-color: transparent; --xy-resize-background-color: var(--metal); background: none; font-family: var(--texto-f); }
  .lienzo :global(.svelte-flow__node) { border-radius: 0; padding: 0; background: none; border: 0; color: var(--t1); text-align: left; }
  .lienzo :global(.svelte-flow__node:focus-visible) { outline: 2px solid var(--luz); outline-offset: 3px; }
  .lienzo :global(.svelte-flow__handle) { width: 9px; height: 9px; rotate: 45deg; border-radius: 0; opacity: 0; }
  .lienzo :global(.svelte-flow__node:hover .svelte-flow__handle.connectable), .lienzo :global(.svelte-flow__node.selected .svelte-flow__handle.connectable) { opacity: 1; }
  .lienzo :global(.svelte-flow__edge-path) { stroke: var(--hondo); stroke-width: 1.4; opacity: 0.62; }
  .lienzo :global(.cable.wifi) { stroke-dasharray: 2 6; } .lienzo :global(.cable.logico) { stroke-dasharray: 10 6; }
  .lienzo :global(.cable.nuevo) { stroke: var(--luz); opacity: 1; } .lienzo :global(.cable.elegido) { stroke: var(--luz); stroke-width: 2.2; opacity: 1; }
  .lienzo :global(.svelte-flow__attribution) { font-size: 9px; color: var(--t3); } .lienzo :global(.svelte-flow__attribution a) { color: var(--t3); }
  .lienzo :global(.svelte-flow__edge-label) { background: none; }
  .mandos { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; padding: 1rem var(--margen) 0.9rem; } .mandos .boton, .mandos .chip { background: #0b0b0e; }
  .grupo-b { display: flex; gap: 0.35rem; }
  .cajon { min-height: 0; padding: 1.3rem var(--margen) 1.3rem 1.4rem; border-left: 1px solid var(--filo); background: #0b0b0e; overflow: auto; }
  .der-c { display: grid; align-content: start; gap: 0.9rem; } .der-c p { margin: 0; }
  .vacia p { font-size: 0.9rem; } .cuenta { margin: 1.4rem 0 0; } .cuenta div { display: flex; justify-content: space-between; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } .cuenta dt { color: var(--t2); } .cuenta dd { margin: 0; font-family: var(--titulos); }
  .cajon li { display: flex; align-items: center; gap: 0.75rem; padding: 0.55rem 0; border-bottom: 1px solid var(--filo); cursor: grab; font-size: 0.9rem; } .cajon li :global(svg) { color: var(--metal); }
  small { display: block; font-size: 0.76rem; color: var(--t3); }
  .rotulo, .nota { font-size: 0.85rem; color: var(--t2); } .nota { color: var(--t3); }
  .iconos { display: flex; flex-wrap: wrap; gap: 0.35rem; } .muestra { width: 1rem; height: 1rem; }
  .choque { max-height: 45vh; overflow: auto; }
  @media (max-width: 1080px) { .editor { margin-bottom: 0; height: calc(100dvh - 19.2rem); } .cuerpo { grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) auto; } .cajon { max-height: 19rem; border-left: 0; border-top: 1px solid var(--filo-fuerte); padding-inline: var(--margen); } .cajon.vacia { display: none; } }
  @media (max-width: 700px) { .mandos { padding-block: 0.7rem; } .mandos .boton.chico span { display: none; } .mandos .boton.chico { padding: 0 0.7rem; } .mandos .principal span { display: inline; } .editor { height: calc(100dvh - 18.4rem); } .cajon { max-height: 14rem; } }
</style>
