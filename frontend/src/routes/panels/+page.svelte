<script lang="ts">
  // Los paneles y escenas de la cuenta: verlos, acomodarlos y guardarlos.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { beforeNavigate, goto } from '$app/navigation';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { Turns } from '#lib/cameras/turns.svelte';
  import { scene } from '#lib/state/scene.svelte';
  import { panelPath, usePanels } from '#lib/state/panels';
  import { ui } from '#lib/state/ui.svelte';
  import Load from '#lib/components/Load.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Menu from '#lib/components/Menu.svelte';
  import EditScene from '#lib/panels/EditScene.svelte';
  import EditPiece from '#lib/panels/EditPiece.svelte';
  import Sort from '#lib/panels/Sort.svelte';
  import PiecePanel from '#lib/panels/PiecePanel.svelte';
  import Grid from '#lib/panels/Grid.svelte';
  import Strip from '#lib/panels/Strip.svelte';
  import { incomplete, pieceName, fresh, TYPE, TYPES, type Piece } from '#lib/panels/types';

  type Panel = E['Panel'];
  interface Draft { name: string; pieces: Piece[]; scene: E['Scene'] | null }
  const r = usePanels(), turns = new Turns(4);
  const id = $derived(page.url.searchParams.get('id')), panel = $derived(r.data?.panels.find((p) => p.id === id) ?? null);
  // Sin panel pedido, el primero.
  $effect(() => { const x = r.data?.panels; if (x?.length && !id) void goto(panelPath(x[0]!.id), { replaceState: true }); });

  let b = $state.raw<Draft | null>(null), history = $state.raw<Draft[]>([]), base = $state.raw<Panel | null>(null), saving = $state(false), error = $state('');
  let edited = $state.raw<Piece | null>(null), opens = $state<'' | 'new' | 'order' | 'scene' | 'add'>(''), newName = $state('');
  let clash = $state.raw<Panel | null>(null);
  const de = (p: Panel): Draft => ({ name: p.name, pieces: p.pieces, scene: p.scene });
  const editing = $derived(!!b), changed = $derived(!!b && !!base && JSON.stringify(b) !== JSON.stringify(de(base)));
  const seen = $derived(b ?? (panel && de(panel)));
  function edits(p: Panel) { base = p; b = de(p); history = []; error = ''; }
  const put = (x: Draft) => { if (b) history = [...history.slice(-49), b]; b = x; };
  const undoes = () => { const u = history.at(-1); if (u) { b = u; history = history.slice(0, -1); } };
  const loose = () => { b = null; base = null; history = []; error = ''; };
  const leave = () => { if (!changed) return loose(); ui.confirms = { title: tr('panels.unsavedChanges'), text: tr('panels.leaveNowTheyRe'), button: tr('panels.discard'), danger: true, run: () => loose() }; };
  beforeNavigate((n) => { if (!changed || !n.to || n.willUnload) return; const a = n.to.url; n.cancel(); ui.confirms = { title: tr('panels.unsavedChanges'), text: tr('panels.leaveNowTheyRe'), button: tr('panels.discard'), danger: true, run: () => { loose(); void goto(a); } }; });
  // Otro panel: se empieza de nuevo.
  $effect(() => { void id; untrack(() => { if (base && base.id !== id) loose(); }); });
  // Lo guardó otra pantalla mientras se acomoda aquí.
  const otherSaved = $derived(!!b && !!base && !!panel && panel.revision !== base.revision);

  async function saves(revision = base?.revision) {
    if (!b || !base || revision === undefined || saving) return;
    saving = true;
    error = '';
    try {
      await request(api.PUT('/panels/{panel}', { params: { path: { panel: base.id } }, body: { revision, name: b.name.trim() || base.name, pieces: b.pieces, scene: b.scene } }));
      clash = null;
      loose();
      await r.load();
    } catch (f) {
      if (f instanceof Failure && f.code === 'revision' && f.detail?.current) clash = f.detail.current as Panel;
      else error = f instanceof Failure ? f.message : tr('common.somethingWentWrong');
    } finally { saving = false; }
  }
  /** Qué hizo la otra pantalla, para decidir. */
  const own = (c: Panel) => { const a = new Map((base?.pieces ?? []).map((p) => [p.id, JSON.stringify(p)])), n = new Set(c.pieces.map((p) => p.id)); return { more: c.pieces.filter((p) => !a.has(p.id)), less: (base?.pieces ?? []).filter((p) => !n.has(p.id)), other: c.pieces.filter((p) => a.has(p.id) && a.get(p.id) !== JSON.stringify(p)) }; };
  const names = (l: Piece[]) => l.map(pieceName).join(', ');

  async function creates(name: string, d: Partial<Draft> = {}) {
    const p = await request(api.POST('/panels', { body: { name, pieces: d.pieces ?? [], scene: d.scene ?? null } }));
    await r.load();
    await goto(panelPath(p.id));
    if (!d.pieces) { const x = r.data?.panels.find((y) => y.id === p.id); if (x) edits(x); }
  }
  async function panelNew(ev: SubmitEvent) { ev.preventDefault(); const n = newName.trim(); if (!n) return; if (await ui.attempt(() => creates(n))) { opens = ''; newName = ''; } }
  const deletes = (p: Panel) => (ui.confirms = { title: tr('panels.deletePanel', { name: p.name }), text: tr('panels.deletedGoodWallShowing'), button: tr('panels.delete'), danger: true, run: async () => { await request(api.DELETE('/panels/{panel}', { params: { path: { panel: p.id } } })); loose(); await r.load(); await goto('/panels', { replaceState: true }); } });
  const full = $derived((r.data?.panels.length ?? 0) >= (r.data?.max.panels ?? 12)), fullPieces = $derived((b?.pieces.length ?? 0) >= (r.data?.max.pieces ?? 24));
  const options = $derived(panel ? [
    { id: 'new', name: tr('panels.newPanel'), not: full ? tr('panels.mostPanels', { n: r.data!.max.panels }) : null, run: () => (opens = 'new') },
    { id: 'duplicar', name: tr('panels.duplicate'), not: full ? tr('panels.mostPanels', { n: r.data!.max.panels }) : null, run: () => void ui.attempt(() => creates(tr('panels.archive', { name: panel!.name }).slice(0, 40), { pieces: panel!.pieces, scene: panel!.scene })) },
    { id: 'order', name: tr('panels.orderWhichOpensFirst'), run: () => (opens = 'order') },
    { id: 'delete', name: tr('panels.delete'), danger: true, run: () => deletes(panel!) },
  ] : []);
  // La escena vale mientras el panel está abierto.
  $effect(() => { const e = seen?.scene ?? null; untrack(() => { if (e) scene.set(e); else scene.remove(); }); return () => scene.remove(); });
  const TEXTS = { move: (n: string) => tr('panels.move', { name: n }), measure: (n: string) => tr('panels.measure', { name: n }), how: tr('panels.arrowsMoveShiftResize'), says: (n: string, location: number, count: number, width: number, height: number) => tr('panels.positionWidthHeight', { name: n, location, from: count, width, height }), removed: (n: string) => tr('panels.removed', { name: n }) };
</script>

<Strip current={id} />
<Load {r} shape="cards">
  {#snippet children(d)}
    <div class="head">
      {#if b && base}<label class="name"><span class="viewer-only">{tr('panels.name')}</span><input class="field" value={b.name} maxlength="40" oninput={(e) => b && (b = { ...b, name: e.currentTarget.value })} /></label>{:else}<h1>{panel?.name ?? tr('common.myPanels')}</h1>{/if}
      <div class="row">
        {#if b}
          <button class="button small" disabled={fullPieces} onclick={() => (opens = 'add')}><Icon n="more" t={16} /> {tr('panels.add')}</button>
          <button class="button small" onclick={() => (opens = 'scene')}><Icon n="sun" t={16} /> {tr('panels.scene')}</button>
          <button class="button small icon" disabled={!history.length} aria-label={tr('panels.undo')} title={tr('panels.undo')} onclick={undoes}><Icon n="undo" t={16} /></button>
          <button class="button small floorPlan" onclick={leave}>{tr('common.cancel')}</button>
          <button class="button small main" disabled={saving || b.pieces.some(incomplete) || !b.name.trim()} onclick={() => saves()}><Icon n="save" t={16} /> {tr('panels.save')}</button>
        {:else if panel}<button class="button small" onclick={() => panel && edits(panel)}><Icon n="arrange" t={16} /> {tr('panels.arrange')}</button><Menu name={tr('panels.more')} {options} />
        {:else}<button class="button main" onclick={() => (opens = 'new')}><Icon n="more" t={16} /> {tr('panels.newPanel')}</button>{/if}
      </div>
    </div>
    {#if error}<p class="warning-t" role="alert">{error}</p>{/if}
    {#if otherSaved}<p class="note" role="status"><Icon n="warning" t={16} /> {tr('panels.anotherScreenSavedPanel')}</p>{/if}
    {#if !d.panels.length}<p class="empty">{tr('panels.dontHavePanelsYet')}</p>
    {:else if id && !panel}<p class="empty">{tr('panels.panelDoesntExist')}</p>
    {:else if seen}
      {#if !seen.pieces.length}<p class="empty">{tr('panels.noPiecesUseArrange')}</p>{/if}
      <Grid pieces={seen.pieces} {editing} name={pieceName} texts={TEXTS} onChange={(l) => b && put({ ...b, pieces: l })}>
        {#snippet piece(x)}<PiecePanel p={x} {turns} />{/snippet}
        {#snippet controls(x)}<button type="button" class="button small icon" aria-label={tr('panels.edit', { name: pieceName(x) })} onclick={() => (edited = x)}><Icon n="pencil" t={16} /></button><button type="button" class="button small icon" aria-label={tr('panels.remove', { name: pieceName(x) })} onclick={() => b && put({ ...b, pieces: b.pieces.filter((y) => y.id !== x.id) })}><Icon n="trash" t={16} /></button>{/snippet}
      </Grid>
    {/if}
  {/snippet}
</Load>

<Dialog open={opens === 'new'} title={tr('panels.newPanel')} onClose={() => (opens = '')}>
  <form onsubmit={panelNew}><label class="label">{tr('panels.name')}<input class="field" bind:value={newName} maxlength="40" required autocomplete="off" /></label><div class="dialog-footer"><button type="button" class="button floorPlan" onclick={() => (opens = '')}>{tr('common.cancel')}</button><button class="button main" disabled={!newName.trim()}>{tr('panels.create')}</button></div></form>
</Dialog>
<Dialog open={opens === 'order'} title={tr('panels.orderWhichOpensFirst')} onClose={() => (opens = '')}>{#if r.data}<Sort d={r.data} onSave={() => r.load()} onClose={() => (opens = '')} />{/if}</Dialog>
<Dialog open={opens === 'scene' && !!b} title={tr('panels.scene')} onClose={() => (opens = '')}>{#if b}<EditScene scene={b.scene} onSave={(x) => { if (b) put({ ...b, scene: x }); opens = ''; }} onClose={() => (opens = '')} />{/if}</Dialog>
<Dialog open={opens === 'add' && !!b} title={tr('panels.add')} onClose={() => (opens = '')}>
  <ul class="types">{#each TYPES as t (t)}<li><button class="button" onclick={() => { if (!b) return; const x = fresh(t); put({ ...b, pieces: [...b.pieces, x] }); opens = ''; if (incomplete(x)) edited = x; }}><Icon n={TYPE[t].icon} t={18} /> {TYPE[t].name()}</button></li>{/each}</ul>
</Dialog>
<Dialog open={!!edited && !!b} title={edited ? pieceName(edited) : ''} onClose={() => (edited = null)}>{#if edited}{#key edited.id}<EditPiece p={edited} onClose={() => (edited = null)} onSave={(x) => { if (b) put({ ...b, pieces: b.pieces.map((y) => (y.id === x.id ? x : y)) }); edited = null; }} />{/key}{/if}</Dialog>
<Dialog open={!!clash} title={tr('panels.anotherScreenSavedPanel')} onClose={() => (clash = null)}>
  {#if clash}{@const s = own(clash)}
    <ul class="diffs">{#if clash.name !== base?.name}<li>{tr('panels.nameDiff', { name: clash.name })}</li>{/if}{#if s.more.length}<li>{tr('panels.moreDiff', { which: names(s.more) })}</li>{/if}{#if s.less.length}<li>{tr('panels.lessDiff', { which: names(s.less) })}</li>{/if}{#if s.other.length}<li>{tr('panels.otherDiff', { which: names(s.other) })}</li>{/if}{#if !s.more.length && !s.less.length && !s.other.length && clash.name === base?.name}<li>{tr('panels.changedOrderScene')}</li>{/if}</ul>
    <div class="dialog-footer"><button class="button floorPlan" onclick={() => (clash = null)}>{tr('common.cancel')}</button><button class="button" onclick={async () => { clash = null; loose(); await r.load(); }}>{tr('panels.keepTheirs')}</button><button class="button danger" onclick={() => clash && saves(clash.revision)}>{tr('panels.saveMineOver')}</button></div>
  {/if}
</Dialog>

<style>
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem 1.4rem; padding: 1.1rem 0; } h1 { margin: 0; font-size: 1.7rem; font-weight: 300; } .name .field { font-size: 1.2rem; min-width: min(20rem, 70vw); }
  .types { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: 0.6rem; } .types .button { width: 100%; justify-content: flex-start; } .diffs { margin: 0 0 1rem; display: grid; gap: 0.3rem; }
</style>
