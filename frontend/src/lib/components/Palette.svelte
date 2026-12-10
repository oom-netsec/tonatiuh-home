<script lang="ts">
  // Paleta de comandos: secciones, vistas, equipos, «¿dónde está?» y mandos. Ctrl/⌘ K o «/».
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import { api, request, type E } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { SECTIONS } from '#lib/sections';
  import { allDevices } from '#lib/state/readings';
  import { searchable, addressText, ago, type } from '#lib/format';
  import Icon from './Icon.svelte';

  interface Option { key: string; text: string; note: string; icon: string; run: () => unknown }
  let d = $state<HTMLDialogElement>(), q = $state(''), sel = $state(0), devices = $state.raw<E['Device'][]>([]), found = $state.raw<E['SearchMatch'][]>([]);
  let turn = 0;
  let wait: ReturnType<typeof setTimeout>;

  $effect(() => {
    if (!d) return;
    if (ui.palette && !d.open) { d.showModal(); q = ''; sel = 0; found = []; void allDevices().then((l) => (devices = l)).catch(() => {}); }
    if (!ui.palette && d.open) d.close();
  });

  const go = (r: string) => () => goto(r);
  const fixed: Option[] = $derived([
    ...SECTIONS.flatMap((s) => [
      { key: s.path, text: s.name, note: tr('common.section'), icon: s.icon, run: go(s.path) },
      ...s.views.filter((v) => v.path !== s.path && (!v.operations || session.can(v.operations))).map((v) => ({ key: v.path, text: `${s.name} · ${v.name}`, note: tr('common.view'), icon: s.icon, run: go(v.path) })),
    ]),
    { key: 'theme', text: tr('common.switchTheme', { theme: session.data?.preferences.theme === 'gold' ? tr('common.ivory') : tr('common.gold') }), note: tr('common.command'), icon: 'sun', run: () => ui.attempt(() => session.prefer({ theme: session.data?.preferences.theme === 'gold' ? 'ivory' : 'gold' })) },
    { key: 'wall', text: tr('common.openWallDisplay'), note: tr('common.command'), icon: 'screen', run: go('/wall') },
    ...(session.can('createDevice') ? [{ key: 'high', text: tr('common.addDevice'), note: tr('common.command'), icon: 'more', run: go('/devices/new') }] : []),
    ...(session.can('takeBackup') ? [{ key: 'backup', text: tr('common.takeBackup'), note: tr('common.command'), icon: 'save', run: go('/operations/backups') }] : []),
    { key: 'logout', text: tr('common.signOut'), note: tr('common.command'), icon: 'logout', run: () => ui.attempt(() => session.logout()) },
  ]);
  const options: Option[] = $derived.by(() => {
    const t = searchable(q.trim()), home = (or: Option) => searchable(`${or.text} ${or.note}`).includes(t);
    if (!t) return fixed.filter((or) => or.note !== tr('common.view')).slice(0, 12);
    const es: Option[] = devices.map((e) => ({ key: e.id, text: e.name, note: `${type(e.type)} · ${addressText(e.interfaces)}`, icon: e.icon, run: go(`/devices/${e.id}`) }));
    const hs: Option[] = found.filter((h) => h.device === null || !devices.some((e) => e.id === h.device)).map((h) => ({ key: `h${h.mac}`, text: h.name || h.mac, note: `${h.where} · ${ago(h.view)}`, icon: 'search', run: go(h.device ? `/devices/${h.device}` : '/devices/pending') }));
    const macs = devices.filter((e) => e.interfaces.some((i) => `${i.mac} ${i.ip} ${i.expectedIp} ${i.where}`.toLowerCase().includes(t))).map((e) => es.find((or) => or.key === e.id)!);
    return [...new Map([...es.filter(home), ...macs, ...fixed.filter(home), ...hs].map((or) => [or.key, or])).values()].slice(0, 12);
  });

  function types() {
    sel = 0;
    clearTimeout(wait);
    const mine = ++turn, t = q.trim();
    if (t.length < 2) { found = []; return; }
    wait = setTimeout(async () => {
      try { const r = await request(api.GET('/network/search', { params: { query: { q: t } } })); if (mine === turn) found = r; } catch { /* la lista local sigue sirviendo */ }
    }, 220);
  }
  function choose(or: Option | undefined) { if (or) { ui.palette = false; void or.run(); } }
  function moveByKey(e: KeyboardEvent) {
    const n = options.length;
    if (e.key === 'ArrowDown') { e.preventDefault(); sel = (sel + 1) % Math.max(1, n); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); sel = (sel - 1 + n) % Math.max(1, n); }
    else if (e.key === 'Enter') { e.preventDefault(); choose(options[sel]); }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<dialog bind:this={d} class="palette" aria-label={tr('common.searchCommands')} onclose={() => (ui.palette = false)} onclick={(e) => { if (e.target === d) ui.palette = false; }}>
  <div class="inside">
    <div class="line">
      <Icon n="search" t={22} />
      <input bind:value={q} oninput={types} onkeydown={moveByKey} placeholder={tr('common.deviceIpView')} role="combobox" aria-expanded="true" aria-controls="lista-paleta" aria-activedescendant={options[sel] ? `op-${sel}` : undefined} aria-label={tr('common.search')} autocomplete="off" spellcheck="false" />
    </div>
    <hr class="horizon" />
    <ul id="lista-paleta" role="listbox" aria-label={tr('common.results')}>
      {#each options as or, i (or.key)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <li id="op-{i}" role="option" aria-selected={i === sel} onpointermove={() => (sel = i)} onclick={() => choose(or)}>
          <Icon n={or.icon} /><span class="grows">{or.text}</span><span class="dim">{or.note}</span>
        </li>
      {:else}<li class="empty">{tr('common.nothingNameTryPart')}</li>{/each}
    </ul>
  </div>
</dialog>

<style>
  .palette { margin: 12vh auto auto; padding: 0; width: min(44rem, calc(100vw - 2rem)); overflow: hidden; }
  .line { display: flex; align-items: center; gap: 1rem; padding: 0 1.4rem; color: var(--metal); }
  input { flex: 1; min-width: 0; height: 4.4rem; border: 0; background: none; outline: none; font: 400 1.25rem var(--titulos); color: var(--t1); }
  input::placeholder { color: var(--t3); }
  ul { max-height: min(56vh, 30rem); overflow: auto; padding: 0.5rem; }
  li { display: flex; align-items: center; gap: 1rem; min-height: 3.1rem; padding: 0.3rem 0.95rem; cursor: pointer; border-left: 2px solid transparent; }
  li .dim { font-size: 0.83rem; text-align: right; }
  li .grows { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  li[aria-selected='true'] { background: var(--velo); border-left-color: var(--metal); color: var(--luz); }
  li.empty { cursor: default; }
  @media (max-width: 700px) { .palette { margin-top: 1rem; } li .dim { font-size: 0.76rem; } }
</style>
