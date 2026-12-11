<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { replaceState } from '$app/navigation';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, download, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useSwitch } from '#lib/state/readings';
  import { progress } from '#lib/state/progress.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { bytes, date, ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Comparer from '#lib/operations/Comparer.svelte';

  const r = use('backups', () => request(api.GET('/backups')), 'backups'), sw = useSwitch();
  let comp = $state.raw<E['Comparison'] | null>(null), eqComp = $state.raw<E['DeviceConfigBackups'] | null>(null), reading = $state(''), shown = $state.raw<{ title: string; text: string } | null>(null);
  let sides = $state<Record<string, { a: string; b: string; pa: string; pb: string }>>({});
  const ORIGIN = { button: tr('operations.manual'), weekly: tr('operations.automatic'), uploaded: tr('operations.uploaded') } as const;
  const texts = (e: E['DeviceConfigBackups']) => e.backups.filter((x) => x.type !== 'binary');
  // Asking the device for its configuration (running, startup) writes to it over SNMP: admins only.
  const live = (id: string | null) => id === 'now' || id === 'start';
  const NOT_LIVE = tr('operations.onlyAdministratorsCanCompare');
  // Each device says it, or the first response that brings it, if it wasn't known yet.
  let seen = $state<Record<string, string>>({}), notes = $state<Record<string, string>>({});
  const noArchives = (e: E['DeviceConfigBackups']) => e.live === false || e.device in seen;
  const side = (e: E['DeviceConfigBackups']) => sides[e.device] ?? (session.isAdmin && !noArchives(e) ? { a: texts(e)[0]?.id ?? 'start', b: 'now', pa: sw.data?.ports[0]?.port ?? '', pb: sw.data?.ports[1]?.port ?? '' } : { a: texts(e)[1]?.id ?? '', b: texts(e)[0]?.id ?? '', pa: sw.data?.ports[0]?.port ?? '', pb: sw.data?.ports[1]?.port ?? '' });
  const put = (e: E['DeviceConfigBackups'], c: object) => (sides[e.device] = { ...side(e), ...c });
  const nameOf = (id: string) => id === 'now' ? tr('operations.runningConfiguration2') : id === 'start' ? tr('operations.startupConfiguration2') : (() => { const x = eqComp?.backups.find((y) => y.id === id); return x ? tr('operations.backup2', { taken: date(x.taken) }) : id; })();

  let note = $state('');
  async function compare(e: E['DeviceConfigBackups'], a: string, b: string, ports = false) {
    note = '';
    delete notes[e.device];
    if (noArchives(e) && (live(a) || live(b))) return; // its reason is already on screen
    if (!session.isAdmin && (live(a) || live(b))) { note = NOT_LIVE; return; }
    reading = e.device;
    try {
      const path = { device: e.device };
      const d = ports
        ? await request(api.GET('/backups/{device}/ports', { params: { path, query: { backup: texts(e)[0]?.id ?? '', a, b } } }))
        : await request(api.GET('/backups/{device}/compare', { params: { path, query: { a, b } } }));
      eqComp = e;
      comp = d;
      scrollTo(0, 0);
      if (!ports && !live(a) && !live(b)) replaceState(`?${new URLSearchParams({ device: e.device, a, b })}`, {});
    } catch (f) { onFail(e, f, f instanceof Failure && f.state === 502 ? tr('operations.deviceDidntAnswerTry') : undefined); } finally { reading = ''; }
  }
  /** A failure is shown next to its device: a floating notice covered the row's buttons. */
  function onFail(e: E['DeviceConfigBackups'], f: unknown, text?: string) {
    if (f instanceof Failure && f.code === 'no_tftp') { seen[e.device] = f.message; delete sides[e.device]; } else notes[e.device] = text ?? (f instanceof Failure ? f.message : tr('operations.somethingWentWrong'));
  }
  // A comparison can be shared by its address.
  let requested = false;
  $effect(() => {
    const p = page.url.searchParams, e = r.data?.find((x) => x.device === p.get('device')), a = p.get('a'), b = p.get('b');
    if (requested || !e || !a || !b) return;
    requested = true;
    // What's running now is read from the switch: from a link it's only selected and compared by hand. For a non-admin, compare() says no without asking for anything.
    if ((live(a) || live(b)) && session.isAdmin) untrack(() => { sides[e.device] = { ...side(e), a, b }; });
    else void compare(e, a, b);
  });
  function close() { comp = null; replaceState(page.url.pathname, {}); }

  const view = (e: E['DeviceConfigBackups'], x: E['Backup']) => ui.attempt(async () => { shown = { title: `${e.name}, ${date(x.taken)}`, text: (await request(api.GET('/backups/{device}/{backup}', { params: { path: { device: e.device, backup: x.id } } }))).text }; });
  async function take(e: E['DeviceConfigBackups']) {
    reading = e.device;
    delete notes[e.device];
    try { await progress.send(tr('common.backupTask', { name: e.name }), request(api.POST('/backups/{device}', { params: { path: { device: e.device } } }))); await r.load(); } catch (f) { onFail(e, f); } finally { reading = ''; }
  }
  const downloadFile = (e: E['DeviceConfigBackups'], x: E['Backup']) => (ui.pin = { title: tr('operations.downloadBackup'), text: tr('operations.fullFileContainsPasswords'), button: tr('operations.download'), run: (pin) => download(`/backups/${e.device}/${x.id}/file`, `${e.device}-${x.id}.${x.type === 'binary' ? 'bin' : x.type === 'json' ? 'json' : 'cfg'}`, pin) });
  const remove = (e: E['DeviceConfigBackups'], x: E['Backup']) => (ui.pin = { title: tr('operations.deleteBackup'), text: tr('operations.deletedForever', { name: e.name, taken: date(x.taken) }), button: tr('operations.delete'), danger: true, run: async (pin) => { await request(api.DELETE('/backups/{device}/{backup}', { params: { path: { device: e.device, backup: x.id }, header: { 'X-Pin': pin } } })); await r.load(); ui.notify(tr('operations.deleted')); } });
  async function upload(e: E['DeviceConfigBackups'], ev: Event) {
    const inp = ev.currentTarget as HTMLInputElement, f = inp.files?.[0];
    inp.value = '';
    if (!f) return;
    if (f.size > 1048576) { ui.notify(tr('operations.fileOver1Mb'), true); return; }
    const b = new Uint8Array(await f.arrayBuffer());
    let s = '';
    for (let i = 0; i < b.length; i += 8192) s += String.fromCharCode(...b.subarray(i, i + 8192));
    await ui.attempt(async () => { await request(api.PUT('/backups/{device}', { params: { path: { device: e.device } }, body: { base64: btoa(s) } })); await r.load(); }, tr('operations.fileSaved'));
  }
  const order = new Order<E['Backup']>('backups', { taken: (x) => Date.parse(x.taken), how: (x) => ORIGIN[x.origin], size: (x) => x.bytes }); // 1.20: the same for every device
</script>

{#if comp}
  <Title title={eqComp?.name ?? tr('operations.comparison')} />
  <Comparer d={comp} {nameOf} onClose={close} />
{:else}
  <Title title={tr('operations.backups')} note={tr('operations.eachDeviceFullConfiguration')} />
  {#if note}<p class="dim row" role="status"><Icon n="info" t={18} /> {note}</p>{/if}
  <Load {r} shape="table" empty={tr('operations.noBackupsYet')}>
    {#snippet children(l)}
      {#each l as e (e.device)}
        {@const ts = texts(e)}
        {@const ld = side(e)}
        {@const cuts = noArchives(e)}
        {@const options = [...(session.isAdmin ? [['now', tr('operations.runningConfiguration')], ...(e.start ? [['start', tr('operations.startupConfiguration')]] : [])] : []), ...ts.map((x) => [x.id, tr('operations.backup', { taken: date(x.taken) })])]}
        <section>
          <div class="head">
            <div><h2>{e.name}</h2><p>{e.backups[0] ? tr('operations.last2', { taken: ago(e.backups[0].taken) }) : tr('operations.noBackup')}. {e.automatic ? tr('operations.takenAutomaticallyEveryWeek') : tr('operations.cantBackedUpAutomatically')}</p></div>
            {#if e.automatic && session.can('takeBackup')}<button class="button main" disabled={!!reading || cuts} aria-describedby={cuts ? `motivo-${e.device}` : undefined} onclick={() => take(e)}><Icon n="save" t={18} /> {reading === e.device ? tr('operations.readingDevice') : tr('operations.takeBackup')}</button>
            {:else if !e.automatic && session.can('uploadBackup')}<label class="button upload"><Icon n="upload" t={18} /> {tr('operations.uploadFile')}<input class="viewer-only" type="file" onchange={(ev) => upload(e, ev)} /></label>{/if}
          </div>
          {#if cuts && session.isAdmin}<p class="row reason" id="motivo-{e.device}" role="status"><Icon n="info" t={18} /> <span>{e.liveUnavailable ?? seen[e.device]}</span></p>{/if}
          {#if notes[e.device]}<p class="row reason warning-t" role="status"><Icon n="warning" t={18} /> <span>{notes[e.device]}</span></p>{/if}
          {#if e.automatic && ts.length && options.length > 1}
            <form class="compare" onsubmit={(ev) => { ev.preventDefault(); void compare(e, ld.a, ld.b); }}>
              <span>{tr('operations.compare')}</span>
              <select class="field" aria-label={tr('operations.firstConfiguration')} value={ld.a} onchange={(ev) => put(e, { a: ev.currentTarget.value })}>{#each options as [v, t] (v)}<option value={v} disabled={cuts && live(v ?? null)}>{t}</option>{/each}</select>
              <span>{tr('operations.with')}</span>
              <select class="field" aria-label={tr('operations.secondConfiguration')} value={ld.b} onchange={(ev) => put(e, { b: ev.currentTarget.value })}>{#each options as [v, t] (v)}<option value={v} disabled={cuts && live(v ?? null)}>{t}</option>{/each}</select>
              <button class="button" disabled={!!reading || ld.a === ld.b || !ld.a || !ld.b || (cuts && (live(ld.a) || live(ld.b)))}><Icon n="compare" t={18} /> {reading === e.device ? tr('operations.loading') : tr('operations.compare')}</button>
            </form>
            {#if e.start && e.device === 'switch' && sw.data && sw.data.ports.length > 1}<!-- the ports to choose from are the main switch's -->
              <form class="compare" onsubmit={(ev) => { ev.preventDefault(); void compare(e, ld.pa, ld.pb, true); }}>
                <span>{tr('operations.port')}</span>
                <select class="field short" aria-label={tr('operations.firstPort')} value={ld.pa} onchange={(ev) => put(e, { pa: ev.currentTarget.value })}>{#each sw.data.ports as p (p.port)}<option value={p.port}>{p.port} {p.description}</option>{/each}</select>
                <span>{tr('operations.with')}</span>
                <select class="field short" aria-label={tr('operations.secondPort')} value={ld.pb} onchange={(ev) => put(e, { pb: ev.currentTarget.value })}>{#each sw.data.ports as p (p.port)}<option value={p.port}>{p.port} {p.description}</option>{/each}</select>
                <button class="button" disabled={!!reading || ld.pa === ld.pb}><Icon n="compare" t={18} /> {tr('operations.comparePorts')}</button>
              </form>
            {/if}
          {/if}
          <div class="box-table"><Sort or={order} /><table class="table tiles">
            <thead><tr><SortHeader or={order} k="taken">{tr('operations.taken')}</SortHeader><SortHeader or={order} k="how">{tr('operations.how')}</SortHeader><SortHeader or={order} k="size" class="right">{tr('operations.size')}</SortHeader><th></th></tr></thead>
            <tbody>
              {#each order.sort(e.backups) as x (x.id)}
                {@const previous = e.backups.slice(e.backups.indexOf(x) + 1).find((y) => y.type !== 'binary')}<!-- the previous one in time, even if the table is sorted by something else -->
                <tr><td class="main">{date(x.taken)}</td><td data-e={tr('operations.how')}>{ORIGIN[x.origin]}</td><td data-e={tr('operations.size')} class="right nums">{bytes(x.bytes)}</td>
                  <td class="right"><div class="row buttons">
                    {#if x.type !== 'binary'}<button class="button small" onclick={() => view(e, x)}><Icon n="eye" t={16} /> {tr('operations.view2')}<span class="viewer-only">: {date(x.taken)}</span></button>{#if previous}<button class="button small" disabled={!!reading} onclick={() => compare(e, previous.id, x.id)}>{tr('operations.whatChanged')}<span class="viewer-only">: {date(x.taken)}</span></button>{/if}{/if}
                    {#if session.can('downloadBackup')}<button class="button small icon" aria-label="{tr('operations.download')}: {date(x.taken)}" title={tr('operations.download')} onclick={() => downloadFile(e, x)}><Icon n="download" t={16} /></button><button class="button small icon danger" aria-label="{tr('operations.delete')}: {date(x.taken)}" title={tr('operations.delete')} onclick={() => remove(e, x)}><Icon n="trash" t={16} /></button>{/if}
                  </div></td></tr>
              {:else}<tr><td colspan="4" class="dim">{tr('operations.noneYet')}</td></tr>{/each}
            </tbody>
          </table></div>
        </section>
      {/each}
    {/snippet}
  </Load>
{/if}

<Dialog open={!!shown} title={shown?.title ?? ''} width="64rem" onClose={() => (shown = null)}>
  <p class="dim">{tr('operations.passwordsMasked')}</p>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <pre tabindex="0">{shown?.text}</pre>
  <div class="dialog-footer"><button class="button" onclick={() => (shown = null)}>{tr('operations.close')}</button></div>
</Dialog>

<style>
  section { margin-bottom: 3.6rem; } .head p { margin-top: 0.3rem; }
  .compare { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 0.9rem; margin: 0 0 0.9rem; color: var(--t2); } .compare .field { width: 19rem; max-width: 100%; } .short { width: 15rem !important; }
  .reason { flex-wrap: nowrap; align-items: flex-start; max-width: 60rem; margin: 0 0 1.1rem; } .reason :global(svg) { flex: none; margin-top: 0.15rem; }
  .box-table { margin-top: 1.4rem; } .buttons { justify-content: flex-end; gap: 0.4rem; } .upload { position: relative; }
  .upload:focus-within { outline: 2px solid var(--light); outline-offset: 3px; }
  pre { max-height: 60vh; overflow: auto; margin: 0; padding: 1rem; border: 1px solid var(--edge); background: #0a0a0c; font: 400 0.82rem/1.6 var(--mono); }
</style>
