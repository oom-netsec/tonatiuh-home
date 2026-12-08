<script lang="ts">
  // Paleta de comandos: secciones, vistas, equipos, «¿dónde está?» y mandos. Ctrl/⌘ K o «/».
  import { di } from '#lib/idioma/idioma.svelte';
  import { goto } from '$app/navigation';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { SECCIONES } from '#lib/secciones';
  import { todosLosEquipos } from '#lib/estado/lecturas';
  import { buscable, direccionTexto, hace, tipo } from '#lib/formato';
  import Icono from './Icono.svelte';

  interface Opcion { clave: string; texto: string; nota: string; icono: string; hacer: () => unknown }
  let d = $state<HTMLDialogElement>(), q = $state(''), sel = $state(0), equipos = $state.raw<E['Equipo'][]>([]), hallados = $state.raw<E['Hallado'][]>([]);
  let turno = 0;
  let espera: ReturnType<typeof setTimeout>;

  $effect(() => {
    if (!d) return;
    if (ui.paleta && !d.open) { d.showModal(); q = ''; sel = 0; hallados = []; void todosLosEquipos().then((l) => (equipos = l)).catch(() => {}); }
    if (!ui.paleta && d.open) d.close();
  });

  const ir = (r: string) => () => goto(r);
  const fijas: Opcion[] = $derived([
    ...SECCIONES.flatMap((s) => [
      { clave: s.ruta, texto: s.nombre, nota: di('comun.seccion'), icono: s.icono, hacer: ir(s.ruta) },
      ...s.vistas.filter((v) => v.ruta !== s.ruta && (!v.operacion || sesion.puede(v.operacion))).map((v) => ({ clave: v.ruta, texto: `${s.nombre} · ${v.nombre}`, nota: di('comun.vista'), icono: s.icono, hacer: ir(v.ruta) })),
    ]),
    { clave: 'tema', texto: di('comun.cambiarTema', { tema: sesion.datos?.preferencias.tema === 'oro' ? di('comun.marfil') : di('comun.oro') }), nota: di('comun.mando'), icono: 'sol', hacer: () => ui.intentar(() => sesion.preferir({ tema: sesion.datos?.preferencias.tema === 'oro' ? 'marfil' : 'oro' })) },
    { clave: 'pared', texto: di('comun.abrirPantallaPared'), nota: di('comun.mando'), icono: 'pantalla', hacer: ir('/pared') },
    ...(sesion.puede('crearEquipo') ? [{ clave: 'alta', texto: di('comun.darAltaEquipo'), nota: di('comun.mando'), icono: 'mas', hacer: ir('/equipos/alta') }] : []),
    ...(sesion.puede('tomarRespaldo') ? [{ clave: 'respaldo', texto: di('comun.tomarRespaldo'), nota: di('comun.mando'), icono: 'guardar', hacer: ir('/operacion/respaldos') }] : []),
    { clave: 'salir', texto: di('comun.salir'), nota: di('comun.mando'), icono: 'salir', hacer: () => ui.intentar(() => sesion.salir()) },
  ]);
  const opciones: Opcion[] = $derived.by(() => {
    const t = buscable(q.trim()), casa = (o: Opcion) => buscable(`${o.texto} ${o.nota}`).includes(t);
    if (!t) return fijas.filter((o) => o.nota !== di('comun.vista')).slice(0, 12);
    const es: Opcion[] = equipos.map((e) => ({ clave: e.id, texto: e.nombre, nota: `${tipo(e.tipo)} · ${direccionTexto(e.interfaces)}`, icono: e.icono, hacer: ir(`/equipos/${e.id}`) }));
    const hs: Opcion[] = hallados.filter((h) => h.equipo === null || !equipos.some((e) => e.id === h.equipo)).map((h) => ({ clave: `h${h.mac}`, texto: h.nombre || h.mac, nota: `${h.donde} · ${hace(h.vista)}`, icono: 'buscar', hacer: ir(h.equipo ? `/equipos/${h.equipo}` : '/equipos/por-aprobar') }));
    const macs = equipos.filter((e) => e.interfaces.some((i) => `${i.mac} ${i.ip} ${i.ipEsperada} ${i.donde}`.toLowerCase().includes(t))).map((e) => es.find((o) => o.clave === e.id)!);
    return [...new Map([...es.filter(casa), ...macs, ...fijas.filter(casa), ...hs].map((o) => [o.clave, o])).values()].slice(0, 12);
  });

  function teclea() {
    sel = 0;
    clearTimeout(espera);
    const mio = ++turno, t = q.trim();
    if (t.length < 2) { hallados = []; return; }
    espera = setTimeout(async () => {
      try { const r = await pedir(api.GET('/red/buscar', { params: { query: { q: t } } })); if (mio === turno) hallados = r; } catch { /* la lista local sigue sirviendo */ }
    }, 220);
  }
  function elegir(o: Opcion | undefined) { if (o) { ui.paleta = false; void o.hacer(); } }
  function tecla(e: KeyboardEvent) {
    const n = opciones.length;
    if (e.key === 'ArrowDown') { e.preventDefault(); sel = (sel + 1) % Math.max(1, n); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); sel = (sel - 1 + n) % Math.max(1, n); }
    else if (e.key === 'Enter') { e.preventDefault(); elegir(opciones[sel]); }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<dialog bind:this={d} class="paleta" aria-label={di('comun.buscarMandar')} onclose={() => (ui.paleta = false)} onclick={(e) => { if (e.target === d) ui.paleta = false; }}>
  <div class="dentro">
    <div class="linea">
      <Icono n="buscar" t={22} />
      <input bind:value={q} oninput={teclea} onkeydown={tecla} placeholder={di('comun.equipoIpVista')} role="combobox" aria-expanded="true" aria-controls="lista-paleta" aria-activedescendant={opciones[sel] ? `op-${sel}` : undefined} aria-label={di('comun.buscar')} autocomplete="off" spellcheck="false" />
    </div>
    <hr class="horizonte" />
    <ul id="lista-paleta" role="listbox" aria-label={di('comun.resultados')}>
      {#each opciones as o, i (o.clave)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <li id="op-{i}" role="option" aria-selected={i === sel} onpointermove={() => (sel = i)} onclick={() => elegir(o)}>
          <Icono n={o.icono} /><span class="crece">{o.texto}</span><span class="tenue">{o.nota}</span>
        </li>
      {:else}<li class="vacio">{di('comun.nadaLlamaAsiPrueba')}</li>{/each}
    </ul>
  </div>
</dialog>

<style>
  .paleta { margin: 12vh auto auto; padding: 0; width: min(44rem, calc(100vw - 2rem)); overflow: hidden; }
  .linea { display: flex; align-items: center; gap: 1rem; padding: 0 1.4rem; color: var(--metal); }
  input { flex: 1; min-width: 0; height: 4.4rem; border: 0; background: none; outline: none; font: 400 1.25rem var(--titulos); color: var(--t1); }
  input::placeholder { color: var(--t3); }
  ul { max-height: min(56vh, 30rem); overflow: auto; padding: 0.5rem; }
  li { display: flex; align-items: center; gap: 1rem; min-height: 3.1rem; padding: 0.3rem 0.95rem; cursor: pointer; border-left: 2px solid transparent; }
  li .tenue { font-size: 0.83rem; text-align: right; }
  li .crece { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  li[aria-selected='true'] { background: var(--velo); border-left-color: var(--metal); color: var(--luz); }
  li.vacio { cursor: default; }
  @media (max-width: 700px) { .paleta { margin-top: 1rem; } li .tenue { font-size: 0.76rem; } }
</style>
