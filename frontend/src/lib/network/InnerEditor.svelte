<script lang="ts">
  import { value } from '#lib/language/values';
  import { tr } from '#lib/language/language.svelte';
  import '#gen/flow.css';
  import { untrack } from 'svelte';
  import { SvelteFlow, Background, BackgroundVariant, ConnectionMode, useSvelteFlow, type Connection, type Edge, type Node } from '@xyflow/svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import { refresh } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { live } from '#lib/state/live.svelte';
  import { type as typeName } from '#lib/format';
  import { useCatalogs } from '#lib/state/readings';
  import QuickEnroll from './QuickEnroll.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Cable from './Cable.svelte';
  import DeviceNode from './DeviceNode.svelte';
  import GroupNode from './GroupNode.svelte';
  import { arrange } from './arrange';
  import { drawRoutes } from './routes';
  import { HEIGHT, WIDTH, AUTO, compare, groupOf, HistoryView, same, join, grid, uuid7, type Draft, type Change } from './diagram';

  const cat = useCatalogs();
  let { diagram, devices, listPending, reload }: { diagram: E['Diagram']; devices: E['Device'][]; listPending: E['Pending'][]; reload: () => Promise<void> } = $props();
  const stream = useSvelteFlow();
  const edits = $derived(session.can('saveDiagram') && !level.wall);
  const PAD = { top: '24px', bottom: '34px', left: '34px', right: '34px' } as const;
  const types = { device: DeviceNode, group: GroupNode }, cableTypes = { cable: Cable };
  const fromServer = (d: E['Diagram']): Draft => ({ nodes: d.nodes, groups: d.groups.filter((g) => !g.automatic && g.id !== AUTO), links: d.links });
  /** «Dispositivos comunes»: lo llena el núcleo y se pinta aparte; no se guarda. */
  const autoOf = (d: E['Diagram']) => d.groups.find((g) => g.automatic || g.id === AUTO) ?? null;
  let auto = $state.raw<E['Group'] | null>(untrack(() => autoOf(diagram)));

  let base = $state.raw<Draft>(untrack(() => fromServer(diagram)));
  let revision = $state(untrack(() => diagram.revision));
  let h = new HistoryView<Draft>(untrack(() => base));
  let current = $state.raw<Draft>(untrack(() => base));
  let hasBefore = $state(false), hasAfter = $state(false), busy = $state(false);
  let nodes = $state.raw<Node[]>([]), edges = $state.raw<Edge[]>([]);
  const dirty = $derived(!same(current, base));
  const byId = $derived(new Map(devices.map((e) => [e.id, e])));
  const stateOf = (id: string) => live.states.get(id) ?? byId.get(id)?.state ?? 'unknown';

  // Solo se recalculan al soltar: dependen del borrador, no de los estados en vivo.
  /** «Dispositivos comunes» en su rejilla. Si el borrador baja más (Acomodar, un arrastre), el grupo baja con él para no quedar encimado; al guardar, el núcleo lo vuelve a poner. */
  const common = $derived.by(() => {
    if (!auto) return { au: null, inAuto: [] as string[], r: null };
    const depth = Math.max(...current.nodes.map((n) => n.y + HEIGHT), ...current.groups.map((x) => x.y + x.height)) + 60, au = { ...auto, y: Math.max(auto.y, depth) };
    const inAuto = (au.devices ?? []).filter((id) => !current.nodes.some((n) => n.device === id));
    return { au, inAuto, r: grid({ ...au, devices: inAuto }) };
  });
  // Las rutas cuentan también con las tarjetas del automático: sus enlaces no las cruzan.
  const routes = $derived(drawRoutes([...current.nodes, ...(common.r?.positions.map((p) => ({ ...p, group: AUTO })) ?? [])], current.links));

  let choose: string | null = null; // lo recién creado queda elegido en cuanto se pinta
  /** Del borrador a lo que pinta Svelte Flow. Conserva lo elegido. */
  function paint() {
    const only = choose ? new Set([choose]) : null, selection = only ?? new Set(nodes.filter((n) => n.selected).map((n) => n.id)), sel = only ?? new Set(edges.filter((e) => e.selected).map((e) => e.id));
    choose = null;
    const g = new Map(current.groups.map((x) => [x.id, x])), pos = new Map(current.nodes.map((n) => [n.device, n]));
    const { au, inAuto, r } = common;
    nodes = [
      ...(au && r ? [{ id: au.id, type: 'group', position: { x: au.x, y: au.y }, width: au.width, height: r.height, zIndex: -1, draggable: false, deletable: false, selected: selection.has(au.id), ariaLabel: tr('network.group22', { title: au.title }), data: { title: au.title, color: au.color, edits: false, onMeasure: read } }] : []),
      ...(au && r ? r.positions.map((q) => { const e = byId.get(q.device); return { id: q.device, type: 'device', parentId: au.id, position: { x: q.x - au.x, y: q.y - au.y }, deletable: false, selected: selection.has(q.device), width: WIDTH, height: HEIGHT, ariaLabel: e?.name ?? tr('network.device'), data: { device: e ?? null, state: stateOf(q.device) } }; }) : []),
      ...current.groups.map((x) => ({ id: x.id, type: 'group', position: { x: x.x, y: x.y }, width: x.width, height: x.height, zIndex: -1, selected: selection.has(x.id), ariaLabel: tr('network.group22', { title: x.title }), data: { title: x.title, color: x.color, edits, onMeasure: read } })),
      ...current.nodes.map((n) => {
        const p = n.group ? g.get(n.group) : undefined, e = byId.get(n.device);
        return { id: n.device, type: 'device', parentId: p?.id, position: { x: n.x - (p?.x ?? 0), y: n.y - (p?.y ?? 0) }, selected: selection.has(n.device), width: WIDTH, height: HEIGHT, ariaLabel: e?.name ?? tr('network.device'), data: { device: e ?? null, state: stateOf(n.device) } };
      }),
    ];
    edges = current.links.flatMap((l) => {
      const there = (id: string) => pos.has(id) || inAuto.includes(id); // 1.20: los del automático también traen sus enlaces
      if (!there(l.a.device) || !there(l.b.device)) return [];
      const path = routes.get(l.id);
      return [{ id: l.id, type: 'cable', source: l.a.device, target: l.b.device, sourceHandle: path?.from ?? 'bottom', targetHandle: path?.to ?? 'top', selected: sel.has(l.id), ariaLabel: tr('network.link2', { name: byId.get(l.a.device)?.name, name2: byId.get(l.b.device)?.name }), data: { type: l.type, mbps: l.mbps, port: l.b.port ?? l.a.port, points: path?.points ?? null, new: !base.links.some((x) => x.id === l.id) } }];
    });
  }
  // Repinta con lo del inventario y los estados en vivo, sin tocar el borrador.
  $effect(() => { void byId; void edits; void [...live.states]; void current; untrack(paint); });
  // Si llega una versión nueva y no hay borrador, se adopta sola.
  $effect(() => { const d = diagram; untrack(() => { if (d.revision !== revision && !dirty && !busy) adopt(d); else if (!dirty && !busy && !same(d.links, base.links)) adopt(d); }); });

  function adopt(d: E['Diagram'], draft?: Draft) {
    base = fromServer(d);
    auto = autoOf(d);
    revision = d.revision;
    h = new HistoryView<Draft>(base);
    if (draft) h.set(draft);
    sync();
  }
  function sync() { current = h.current; hasBefore = h.hasBefore; hasAfter = h.hasAfter; }
  function set(b: Draft) { if (!same(b, current)) { h.set(b); sync(); } else paint(); }
  const undo = () => { h.undo(); sync(); };
  const redo = () => { h.redo(); sync(); };

  /** De lo pintado al borrador: posiciones absolutas y a qué grupo cayó cada quien. */
  function read() {
    const abs = (n: Node) => { const p = n.parentId ? nodes.find((x) => x.id === n.parentId) : undefined; return { x: Math.round(n.position.x + (p?.position.x ?? 0)), y: Math.round(n.position.y + (p?.position.y ?? 0)) }; };
    const groups = current.groups.flatMap((g) => { const n = nodes.find((x) => x.id === g.id); return n ? [{ ...g, x: Math.round(n.position.x), y: Math.round(n.position.y), width: Math.round(n.width ?? n.measured?.width ?? g.width), height: Math.round(n.height ?? n.measured?.height ?? g.height) }] : []; });
    const g0 = nodes.find((x) => x.id === AUTO), inside = (q: { x: number; y: number }) => !!g0 && q.x + WIDTH / 2 >= g0.position.x && q.x + WIDTH / 2 <= g0.position.x + (g0.width ?? 0) && q.y + HEIGHT / 2 >= g0.position.y && q.y + HEIGHT / 2 <= g0.position.y + (g0.height ?? 0);
    // Soltar uno en «Dispositivos comunes» lo manda ahí: el núcleo quita su Nodo si cabe, o contesta 400 (solo_comunes).
    const graphNodes = current.nodes.flatMap((m) => { const n = nodes.find((x) => x.id === m.device); if (!n) return []; const q = abs(n); return [{ ...m, ...q, group: inside(q) ? AUTO : groupOf(q.x, q.y, groups) }]; });
    for (const n of nodes) if (n.parentId === AUTO && !graphNodes.some((m) => m.device === n.id)) { const q = abs(n); if (!inside(q)) graphNodes.push({ device: n.id, ...q, group: groupOf(q.x, q.y, groups) }); } // arrastrado fuera: se queda donde cayó
    const there = new Set(graphNodes.map((n) => n.device));
    const links = current.links.filter((l) => edges.some((e) => e.id === l.id) || !there.has(l.a.device) || !there.has(l.b.device));
    set({ nodes: graphNodes, groups, links });
  }

  function connect(c: Connection) {
    if (!c.source || !c.target || c.source === c.target) return;
    if (current.links.some((l) => [l.a.device, l.b.device].sort().join() === [c.source, c.target].sort().join())) { ui.notify(tr('network.twoAlreadyLinked')); return; }
    const id = uuid7();
    choose = id;
    set({ ...current, links: [...current.links, { id, a: { device: c.source, port: null }, b: { device: c.target, port: null }, type: 'cable', origin: 'manual', mbps: null }] });
  }

  const selection = $derived(nodes.filter((n) => n.selected));
  const selNode = $derived(selection.length === 1 ? selection[0]! : null);
  const selDevice = $derived(selNode?.type === 'device' ? (byId.get(selNode.id) ?? null) : null);
  const selGroup = $derived(selNode?.type === 'group' ? (current.groups.find((g) => g.id === selNode.id) ?? null) : null);
  const autoSel = $derived(selNode?.type === 'group' && selNode.id === auto?.id ? auto : null);
  const enlaceSel = $derived.by(() => { const e = edges.find((x) => x.selected); return e ? (current.links.find((l) => l.id === e.id) ?? null) : null; });
  const COLORS = ['#E8C766', '#B88A2B', '#F4EFE4', '#918B7E'];

  function group() {
    const ns = current.nodes.filter((n) => selection.some((x) => x.id === n.device));
    if (ns.length < 2) return;
    const x = Math.min(...ns.map((n) => n.x)) - 34, y = Math.min(...ns.map((n) => n.y)) - 64;
    const g: E['Group'] = { id: uuid7(), title: tr('network.newGroup'), color: COLORS[1]!, x, y, width: Math.max(...ns.map((n) => n.x)) + WIDTH + 34 - x, height: Math.max(...ns.map((n) => n.y)) + HEIGHT + 34 - y };
    choose = g.id;
    set({ ...current, groups: [...current.groups, g], nodes: current.nodes.map((n) => (ns.includes(n) ? { ...n, group: g.id } : n)) });
  }
  function align() {
    const ids = new Set(selection.map((n) => n.id)), ns = current.nodes.filter((n) => ids.has(n.device));
    if (ns.length < 2) return;
    const med = (k: 'x' | 'y') => Math.round(ns.reduce((s, n) => s + n[k], 0) / ns.length);
    const range = (k: 'x' | 'y') => Math.max(...ns.map((n) => n[k])) - Math.min(...ns.map((n) => n[k]));
    const axis = range('x') < range('y') ? 'x' : 'y', v = med(axis);
    set({ ...current, nodes: current.nodes.map((n) => (ids.has(n.device) ? { ...n, [axis]: v, group: groupOf(axis === 'x' ? v : n.x, axis === 'y' ? v : n.y, current.groups) } : n)) });
  }
  async function sort() {
    busy = true;
    try { set(await arrange(current)); setTimeout(frame, 60); } catch { ui.notify(tr('network.couldntArrangeDiagram'), true); } finally { busy = false; }
  }
  const frame = () => void stream.fitView({ padding: PAD, minZoom: 0.2, duration: level.noMotion ? 0 : 700 });
  const linkChanges = (c: Partial<E['Link']>) => enlaceSel && set({ ...current, links: current.links.map((l) => (l.id === enlaceSel.id ? { ...l, ...c } : l)) });
  const groupChanges = (c: Partial<E['Group']>) => selGroup && set({ ...current, groups: current.groups.map((g) => (g.id === selGroup.id ? { ...g, ...c } : g)) });
  async function iconChanges(icon: string) {
    const e = selDevice;
    if (!e) return;
    await ui.attempt(async () => { await request(api.PATCH('/devices/{device}', { params: { path: { device: e.id } }, body: { revision: e.revision, changes: { name: e.name, type: e.type, icon } } })); refresh('inventory'); });
  }

  // Si el cajón le quita sitio al lienzo (iPad vertical, teléfono), se vuelve a encuadrar.
  let before = 0;
  function heightChanges(h: number) { if (before && Math.abs(h - before) > 60) frame(); before = h; }

  // Lo que aún no está en el diagrama
  const away = $derived(devices.filter((e) => e.stage !== 'retired' && !current.nodes.some((n) => n.device === e.id) && !(auto?.devices ?? []).includes(e.id)));
  let enroll = $state.raw<{ mac: E['Pending']; x: number; y: number } | null>(null), drawer = $state(false), canvas = $state<HTMLElement>();
  function put(device: string, x: number, y: number) { set({ ...current, nodes: [...current.nodes, { device, x: Math.round(x), y: Math.round(y), group: groupOf(x, y, current.groups) }] }); }
  const center = () => { const r = canvas!.getBoundingClientRect(), p = stream.screenToFlowPosition({ x: r.left + r.width / 2, y: r.top + r.height / 2 }); return { x: p.x - WIDTH / 2, y: p.y - HEIGHT / 2 }; };
  function loose(e: DragEvent) {
    const t = e.dataTransfer?.getData('text/plain') ?? '';
    if (!edits || !t.startsWith('tonatiuh:')) return;
    e.preventDefault();
    const p = stream.screenToFlowPosition({ x: e.clientX, y: e.clientY }), [, cssClass, id] = /^tonatiuh:(\w+):(.+)$/.exec(t) ?? [];
    if (cssClass === 'device' && away.some((x) => x.id === id)) put(id!, p.x - WIDTH / 2, p.y - HEIGHT / 2);
    const mac = listPending.find((x) => x.mac === id);
    if (cssClass === 'mac' && mac) enroll = { mac, x: p.x - WIDTH / 2, y: p.y - HEIGHT / 2 };
  }
  const drags = (t: string) => (e: DragEvent) => { e.dataTransfer?.setData('text/plain', `tonatiuh:${t}`); };

  // Guardar: primero el diagrama (ahí se sabe si alguien ganó), luego los enlaces.
  let clash = $state.raw<{ own: E['Diagram']; changes: Change[] } | null>(null);
  async function save() {
    if (!dirty || busy) return;
    busy = true;
    try {
      const d = await request(api.PUT('/network/diagrams/{diagram}', { params: { path: { diagram: diagram.id } }, body: { revision, nodes: current.nodes, groups: current.groups } }));
      const old = new Map(base.links.map((l) => [l.id, l])), body = (l: E['Link']) => ({ a: l.a, b: l.b, type: l.type });
      const created = new Map<string, E['Link']>();
      let done = [...base.links]; // los enlaces como van quedando en el núcleo, por si ni siquiera se puede volver a leer
      // Si releer falla, vale lo que contestó el PUT (su revisión) con los enlaces que sí entraron: el siguiente guardado no choca contra uno mismo.
      const reread = () => request(api.GET('/network/diagrams/{diagram}', { params: { path: { diagram: d.id } } })).catch(() => ({ ...d, links: done }));
      try {
        for (const l of current.links) {
          const v = old.get(l.id);
          if (!v) { const n = await request(api.POST('/network/links', { body: body(l) })); created.set(l.id, n); done = [...done, n]; }
          else if (!same(body(v), body(l))) { await request(api.PATCH('/network/links/{link}', { params: { path: { link: l.id } }, body: body(l) })); done = done.map((x) => (x.id === l.id ? { ...x, ...body(l) } : x)); }
        }
        for (const v of base.links) if (!current.links.some((l) => l.id === v.id)) { await request(api.DELETE('/network/links/{link}', { params: { path: { link: v.id } } })); done = done.filter((x) => x.id !== v.id); }
      } catch (f) {
        // No es atómico (el contrato guarda los enlaces aparte): lo que sí entró queda como base, con el id que le dio el núcleo, y lo que falta sigue en el borrador.
        adopt(await reread(), { ...current, links: current.links.map((l) => created.get(l.id) ?? l) });
        throw f;
      }
      const final = await reread();
      adopt(final);
      void reload();
      ui.notify(tr('network.diagramSaved'));
    } catch (f) {
      if (f instanceof Failure && f.state === 409) {
        try {
          const own = await request(api.GET('/network/diagrams/{diagram}', { params: { path: { diagram: diagram.id } } }));
          clash = { own, changes: compare(base, current, fromServer(own)) };
        } catch (g) { ui.failed(g); }
      } else {
        // 400 solo_comunes: lo que se soltó en «Dispositivos comunes» y no cabe ahí regresa a donde estaba
        if (f instanceof Failure && (f.code === 'common_only' || f.key === 'error.diagram.common_only')) /* la clave, de respaldo mientras el núcleo diga «nodos» */ set({ ...current, nodes: current.nodes.flatMap((n) => (n.group !== AUTO ? [n] : base.nodes.filter((m) => m.device === n.device))) });
        ui.failed(f);
      }
    } finally { busy = false; }
  }
  const stay = () => { if (clash) adopt(clash.own); clash = null; };
  const over = () => { if (clash) { adopt(clash.own, join(base, current, fromServer(clash.own))); ui.notify(tr('network.yoursWasAppliedTop')); } clash = null; };
  const tip = (p: E['Link']['a']) => `${byId.get(p.device)?.name ?? tr('network.device')}${p.port ? ` (${p.port})` : ''}`;
  const said = (c: Change, v: Change['base']) => { if (!v) return tr('network.not'); if ('type' in v) return [tip(v.a), tip(v.b), tr(v.type === 'cable' ? 'network.cable' : v.type === 'wifi' ? 'network.wiFi' : 'network.logical'), v.mbps ? `${v.mbps} Mb/s` : ''].filter(Boolean).join(' · '); if ('device' in v) { const g = [...current.groups, ...base.groups].find((x) => x.id === v.group)?.title; return tr('network.position', { x: Math.round(v.x), y: Math.round(v.y), group: g ? tr('network.inGroup', { g }) : '' }); } return `«${v.title}», ${Math.round(v.width)} × ${Math.round(v.height)}`; };
  const who = (c: Change) => { const v = c.mine ?? c.own ?? c.base; return c.type === 'node' ? (byId.get(c.id)?.name ?? tr('network.device')) : c.type === 'link' ? tr('network.betweenLink', { to: byId.get((v as E['Link']).a.device)?.name ?? '', b: byId.get((v as E['Link']).b.device)?.name ?? '' }) : tr('network.group22', { title: (v as E['Group']).title }); };

  let leaving = false;
  beforeNavigate((nav) => {
    if (!dirty || leaving) return;
    nav.cancel();
    const a = nav.to?.url;
    if (nav.type !== 'leave' && a) ui.confirms = { title: tr('network.unsavedDraft'), text: tr('network.leaveEverythingMovedSince'), button: tr('network.leaveWithoutSaving'), danger: true, run: () => { leaving = true; void goto(a.pathname + a.search); } };
  });
  function moveByKey(e: KeyboardEvent) {
    if (!edits || (e.target as HTMLElement).closest('input, select, textarea, dialog') || !(e.ctrlKey || e.metaKey)) return;
    const k = e.key.toLowerCase();
    if (k === 'z') { e.preventDefault(); if (e.shiftKey) redo(); else undo(); }
    else if (k === 'y') { e.preventDefault(); redo(); }
    else if (k === 's') { e.preventDefault(); void save(); }
  }
</script>

<svelte:window onkeydown={moveByKey} />

<div class="editor">
  <div class="controls">
    {#if edits}
      <div class="group-b" role="group" aria-label={tr('network.history2')}>
        <button class="button icon small" aria-label={tr('network.undoCtrlZ')} title={tr('network.undo')} disabled={!hasBefore} onclick={undo}><Icon n="undo" t={18} /></button>
        <button class="button icon small" aria-label={tr('network.redoCtrlShiftZ')} title={tr('network.redo')} disabled={!hasAfter} onclick={redo}><Icon n="redo" t={18} /></button>
      </div>
      <div class="group-b" role="group" aria-label={tr('network.layout')}>
        <button class="button small" disabled={busy} onclick={sort}><Icon n="arrange" t={18} /><span>{tr('network.arrange')}</span></button>
        <button class="button small" disabled={selection.length < 2} onclick={group}><Icon n="group" t={18} /><span>{tr('network.group')}</span></button>
        <button class="button small" disabled={selection.length < 2} onclick={align}><Icon n="align" t={18} /><span>{tr('network.align')}</span></button>
        <button class="button small" aria-expanded={drawer} onclick={() => (drawer = !drawer)}><Icon n="more" t={18} /><span>{tr('network.set', { count: away.length + listPending.length ? ` (${away.length + listPending.length})` : '' })}</span></button>
      </div>
    {/if}
    <button class="button icon small" aria-label={tr('network.fitAll')} title={tr('network.fitAll')} onclick={frame}><Icon n="frame" t={18} /></button>
    {#if edits}
      <button class="button small main" disabled={!dirty || busy} onclick={save}><Icon n="save" t={18} /><span>{busy ? tr('network.oneMoment') : dirty ? tr('network.saveDraft') : tr('network.saved')}</span></button>
    {:else}<span class="chip"><Icon n="eye" t={16} /> {tr('network.readOnly')}</span>{/if}
  </div>
  <div class="body">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="canvas" bind:this={canvas} bind:clientHeight={null, heightChanges} ondragover={(e) => { if (edits) e.preventDefault(); }} ondrop={loose}>
    <SvelteFlow bind:nodes bind:edges nodeTypes={types} edgeTypes={cableTypes} fitView fitViewOptions={{ padding: PAD, minZoom: 0.44 }} minZoom={0.2} maxZoom={2} snapGrid={[10, 10]} connectionMode={ConnectionMode.Loose} connectionRadius={34}
      nodesDraggable={edits} nodesConnectable={edits} elementsSelectable deleteKey={edits ? ['Delete', 'Backspace'] : null} zIndexMode="manual" elevateNodesOnSelect={false}
      onnodedragstop={read} onselectiondragstop={read} ondelete={read} onconnect={connect} forceColorMode="dark"
      ariaLabelConfig={{ 'node.a11yDescription.default': tr('network.pressEnterSpaceSelect'), 'edge.a11yDescription.default': tr('network.pressEnterSpaceSelect2'), 'handle.ariaLabel': tr('network.connector') }}>
      <Background variant={BackgroundVariant.Dots} gap={40} size={1.2} />
    </SvelteFlow>
  </div>

  {#if edits && drawer}
    <aside class="drawer" aria-label={tr('network.devicesArentDiagram')}>
      <div class="row between"><h3>{tr('network.notDiagram')}</h3><button class="button floorPlan icon small" aria-label={tr('network.close')} onclick={() => (drawer = false)}><Icon n="close" t={18} /></button></div>
      <p class="dim">{tr('network.dragThemCanvasTap')}</p>
      <ul>
        {#each listPending as m (m.mac)}
          <li draggable="true" ondragstart={drags(`mac:${m.mac}`)}><Icon n="device" /><span class="grows">{m.vendor || tr('network.unknownVendor')}<small class="mono">{m.mac}</small></span><button class="button small" onclick={() => (enroll = { mac: m, ...center() })}>{tr('network.approve')}</button></li>
        {/each}
        {#each away as e (e.id)}
          <li draggable="true" ondragstart={drags(`device:${e.id}`)}><Icon n={e.icon} /><span class="grows">{e.name}<small>{typeName(e.type)}</small></span><button class="button small" onclick={() => { const c = center(); put(e.id, c.x, c.y); }}>{tr('network.add2')}</button></li>
        {:else}{#if !listPending.length}<li class="dim">{tr('network.everyDeviceAlreadyDiagram')}</li>{/if}{/each}
      </ul>
    </aside>
  {:else if selDevice || selGroup || enlaceSel || autoSel}
    <aside class="drawer right-c" aria-label={tr('network.selection')}>
      {#if selDevice}
        <h3>{selDevice.name}</h3>
        <p class="dim">{typeName(selDevice.type)} · {selDevice.interfaces[0]?.where ?? tr('network.noKnownConnection')}</p>
        {#if edits}
          <p class="caption">{tr('network.icon')}</p>
          <div class="icons">{#each cat.data?.icons ?? [] as k (k)}<button class="button icon small" aria-label={typeName(k)} aria-pressed={selDevice.icon === k} onclick={() => iconChanges(k)}><Icon n={k} t={18} /></button>{/each}</div>
        {/if}
        <a class="button" href="/devices/{selDevice.id}">{tr('network.openDevicePage')}</a>
        {#if edits}<button class="button danger" onclick={() => { const id = selDevice.id; set({ ...current, nodes: current.nodes.filter((n) => n.device !== id) }); }}>{tr('network.removeDiagram')}</button><p class="note">{tr('network.staysInventory')}</p>{/if}
      {:else if autoSel}
        <h3>{autoSel.title}</h3>
        <p class="note">{tr('network.tonatiuhFillsCannotRenamed')}</p>
      {:else if selGroup}
        <h3>{tr('network.group2')}</h3>
        {#if edits}
          <label class="label">{tr('network.title')} <input class="field" value={selGroup.title} maxlength="60" onchange={(e) => groupChanges({ title: e.currentTarget.value })} /></label>
          <p class="caption">{tr('network.borderColor')}</p>
          <div class="icons">{#each COLORS as c (c)}<button class="button icon small" aria-label={tr('network.color', { c })} aria-pressed={selGroup.color === c} onclick={() => groupChanges({ color: c })}><i class="shows" style:background={c}></i></button>{/each}</div>
          <button class="button danger" onclick={() => { const id = selGroup.id; set({ ...current, groups: current.groups.filter((g) => g.id !== id), nodes: current.nodes.map((n) => (n.group === id ? { ...n, group: null } : n)) }); }}>{tr('network.ungroup')}</button>
        {:else}<p>{selGroup.title}</p>{/if}
      {:else if enlaceSel}
        <h3>{tr('network.link')}</h3>
        <p class="dim">{tr('network.with', { name: byId.get(enlaceSel.a.device)?.name, name2: byId.get(enlaceSel.b.device)?.name })}</p>
        {#if edits}
          <label class="label">{tr('network.type')} <select class="field" value={enlaceSel.type} onchange={(e) => linkChanges({ type: e.currentTarget.value as E['Link']['type'] })}><option value="cable">{tr('network.cable')}</option><option value="wifi">{tr('network.wiFi')}</option><option value="logical">{tr('network.logical')}</option></select></label>
          <label class="label">{tr('network.port', { name: byId.get(enlaceSel.a.device)?.name })} <input class="field" value={enlaceSel.a.port ?? ''} onchange={(e) => linkChanges({ a: { ...enlaceSel.a, port: e.currentTarget.value.trim() || null } })} /></label>
          <label class="label">{tr('network.port', { name: byId.get(enlaceSel.b.device)?.name })} <input class="field" value={enlaceSel.b.port ?? ''} onchange={(e) => linkChanges({ b: { ...enlaceSel.b, port: e.currentTarget.value.trim() || null } })} /></label>
          <button class="button danger" onclick={() => { const id = enlaceSel.id; set({ ...current, links: current.links.filter((l) => l.id !== id) }); }}>{tr('network.removeLink')}</button>
        {:else}<p>{enlaceSel.type === 'wifi' ? tr('network.wiFi') : value(enlaceSel.type)}{enlaceSel.mbps ? tr('network.aMbS', { mbps: enlaceSel.mbps }) : ''}</p>{/if}
      {/if}
    </aside>
  {:else}
    <aside class="drawer blank" aria-label={tr('network.selection')}>
      <p class="dim">{edits ? tr('network.selectCardLinkGroup') : tr('network.selectCardLinkSee')}</p>
      <dl class="account"><div><dt>{tr('network.diagram')}</dt><dd>{current.nodes.length}</dd></div><div><dt>{tr('network.links')}</dt><dd>{current.links.length}</dd></div><div><dt>{tr('network.groups')}</dt><dd>{current.groups.length}</dd></div></dl>
    </aside>
  {/if}
  </div>
</div>

{#if enroll}<QuickEnroll mac={enroll.mac} onClose={() => (enroll = null)} onCreate={(e) => { const a = enroll!; enroll = null; refresh('inventory'); put(e.id, a.x, a.y); }} />{/if}

<Dialog open={!!clash} title={tr('network.someoneSavedBefore')} width="54rem" onClose={() => (clash = null)}>
  <p class="dim">{tr('network.theirVersionRevisionAlready', { revision: clash?.own.revision })}</p>
  <div class="box-table clash">
    <table class="table tiles">
      <thead><tr><th>{tr('network.what')}</th><th>{tr('network.yours')}</th><th>{tr('network.savedVersion')}</th><th>{tr('network.mergedResult')}</th></tr></thead>
      <tbody>
        {#each clash?.changes ?? [] as c (c.type + c.id)}
          <tr><td class="main">{who(c)}</td><td data-e={tr('network.yours')}>{same(c.base, c.mine) ? tr('network.same') : said(c, c.mine)}</td><td data-e={tr('network.savedVersion')}>{same(c.base, c.own) ? tr('network.same') : said(c, c.own)}</td><td data-e={tr('network.mergedResult')}>{#if c.collides}<span class="warning-t">{tr('network.conflictYoursKept')}</span>{:else}{same(c.base, c.mine) ? tr('network.savedVersion2') : tr('network.yours2')}{/if}</td></tr>
        {:else}<tr><td colspan="4" class="dim">{tr('network.onlyRevisionNumberChanged')}</td></tr>{/each}
      </tbody>
    </table>
  </div>
  <div class="dialog-footer">
    <button class="button floorPlan" onclick={() => (clash = null)}>{tr('network.keepEditing')}</button>
    <button class="button" onclick={stay}>{tr('network.useSavedVersion')}</button>
    <button class="button main" onclick={over}>{tr('network.applyMineTop', { count: tr('network.changes', { n: clash?.changes.filter((c) => !same(c.base, c.mine)).length ?? 0 }) })}</button>
  </div>
</Dialog>

<style>
  .editor { display: grid; grid-template-rows: auto minmax(0, 1fr); height: max(30rem, calc(100dvh - 15.6rem)); margin: calc(clamp(1.2rem, 2.4vh, 2rem) * -1) calc(var(--margen) * -1) -3rem; overflow: hidden; }
  .body { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; min-height: 0; border-top: 1px solid var(--filo); }
  .canvas { position: relative; min-height: 0; background: radial-gradient(ellipse at 50% 30%, #100f0e, var(--fondo) 70%); }
  .canvas :global(.svelte-flow) { --xy-background-color: transparent; --xy-background-pattern-color: #26221a; --xy-handle-background-color: #0c0c0f; --xy-handle-border-color: var(--hondo); --xy-edge-stroke: var(--hondo); --xy-connectionline-stroke: var(--luz); --xy-selection-background-color: var(--velo); --xy-selection-border: 1px solid var(--metal); --xy-attribution-background-color: transparent; --xy-resize-background-color: var(--metal); background: none; font-family: var(--texto-f); }
  .canvas :global(.svelte-flow__node) { border-radius: 0; padding: 0; background: none; border: 0; color: var(--t1); text-align: left; }
  .canvas :global(.svelte-flow__node:focus-visible) { outline: 2px solid var(--luz); outline-offset: 3px; }
  .canvas :global(.svelte-flow__handle) { width: 9px; height: 9px; rotate: 45deg; border-radius: 0; opacity: 0; }
  .canvas :global(.svelte-flow__node:hover .svelte-flow__handle.connectable), .canvas :global(.svelte-flow__node.selected .svelte-flow__handle.connectable) { opacity: 1; }
  .canvas :global(.svelte-flow__edge-path) { stroke: var(--hondo); stroke-width: 1.4; opacity: 0.62; }
  .canvas :global(.cable.wifi) { stroke-dasharray: 2 6; } .canvas :global(.cable.logical) { stroke-dasharray: 10 6; }
  .canvas :global(.cable.new) { stroke: var(--luz); opacity: 1; } .canvas :global(.cable.chosen) { stroke: var(--luz); stroke-width: 2.2; opacity: 1; }
  .canvas :global(.svelte-flow__attribution) { font-size: 9px; color: var(--t3); } .canvas :global(.svelte-flow__attribution a) { color: var(--t3); }
  .canvas :global(.svelte-flow__edge-label) { background: none; }
  .controls { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; padding: 1rem var(--margen) 0.9rem; } .controls .button, .controls .chip { background: #0b0b0e; }
  .group-b { display: flex; gap: 0.35rem; }
  .drawer { min-height: 0; padding: 1.3rem var(--margen) 1.3rem 1.4rem; border-left: 1px solid var(--filo); background: #0b0b0e; overflow: auto; }
  .right-c { display: grid; align-content: start; gap: 0.9rem; } .right-c p { margin: 0; }
  .blank p { font-size: 0.9rem; } .account { margin: 1.4rem 0 0; } .account div { display: flex; justify-content: space-between; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } .account dt { color: var(--t2); } .account dd { margin: 0; font-family: var(--titulos); }
  .drawer li { display: flex; align-items: center; gap: 0.75rem; padding: 0.55rem 0; border-bottom: 1px solid var(--filo); cursor: grab; font-size: 0.9rem; } .drawer li :global(svg) { color: var(--metal); }
  small { display: block; font-size: 0.76rem; color: var(--t3); }
  .caption, .note { font-size: 0.85rem; color: var(--t2); } .note { color: var(--t3); }
  .icons { display: flex; flex-wrap: wrap; gap: 0.35rem; } .shows { width: 1rem; height: 1rem; }
  .clash { max-height: 45vh; overflow: auto; }
  @media (max-width: 1080px) { .editor { margin-bottom: 0; height: calc(100dvh - 19.2rem); } .body { grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) auto; } .drawer { max-height: 19rem; border-left: 0; border-top: 1px solid var(--filo-fuerte); padding-inline: var(--margen); } .drawer.blank { display: none; } }
  @media (max-width: 700px) { .controls { padding-block: 0.7rem; } .controls .button.small span { display: none; } .controls .button.small { padding: 0 0.7rem; } .controls .main span { display: inline; } .editor { height: calc(100dvh - 18.4rem); } .drawer { max-height: 14rem; } }
</style>
