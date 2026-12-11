<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh } from '#lib/state/resource.svelte';
  import { useCatalogs } from '#lib/state/readings';
  import { ui } from '#lib/state/ui.svelte';
  import { type as typeName } from '#lib/format';
  import { fieldName } from '#lib/changes';
  import Dialog from '#lib/components/Dialog.svelte';
  import DetailFields from './DetailFields.svelte';
  import { link } from './detail';
  import RoleFields from './RoleFields.svelte';
  import VideoFields from './VideoFields.svelte';
  import { buildStreams, write, videoOf, type Video } from './streams';
  import Icon from '#lib/components/Icon.svelte';

  let { device, onClose }: { device: E['Device']; onClose: () => void } = $props();
  const cat = useCatalogs();
  type DiffLine = { mac: string; ipMode: E['Interface']['ipMode']; expectedIp: string };
  const lines = (e: E['Device']): DiffLine[] => e.interfaces.flatMap((i) => (i.mac ? [{ mac: i.mac, ipMode: i.ipMode, expectedIp: i.expectedIp ?? '' }] : []));
  let is = $state(untrack(() => lines(device)));
  let isAntes = $state(untrack(() => JSON.stringify(lines(device))));
  const MAC = /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/, IP = /^((25[0-5]|2[0-4]\d|1?\d?\d)(\.(?!$)|$)){4}$/;
  const MODES = [['fixed', tr('devices.staticDevice')], ['reservation', tr('devices.reservedModem')], ['dhcp', 'DHCP'], ['none', tr('devices.noIp')]] as const;
  let video = $state<Video>(untrack(() => videoOf(device.streams))), vText = $state(untrack(() => write(device.streams)));
  const videoText = (e: E['Device']) => `${videoOf(e.streams)} ${write(e.streams)}`;
  let vBefore = $state(untrack(() => videoText(device)));
  const clean = (l: DiffLine[]): DiffLine[] => l.map((i) => ({ ...i, mac: i.mac.trim().toLowerCase(), expectedIp: i.expectedIp.trim() }));
  function review(l: DiffLine[]): string {
    if (l.some((i) => !MAC.test(i.mac))) return tr('devices.eachMacSixPairs');
    if (new Set(l.map((i) => i.mac)).size !== l.length) return tr('devices.duplicateMac');
    if (l.some((i) => i.expectedIp && !IP.test(i.expectedIp))) return tr('devices.expectedIpIsntValid');
    return '';
  }
  const de = (e: E['Device']) => ({ name: e.name, type: e.type, icon: e.icon, model: e.model, owner: e.owner, notes: e.notes, monitoring: { ...e.monitoring }, networkRole: { ...e.networkRole } });
  const detailOf = (e: E['Device']) => ({ serial: e.serial ?? '', softwareOs: e.softwareOs ?? '', softwareVersion: e.softwareVersion ?? '', purchase: e.purchase ?? '', warranty: e.warranty ?? '', labels: [...(e.labels ?? [])], documents: (e.documents ?? []).map((d) => ({ ...d })) });
  let detail = $state(untrack(() => detailOf(device)));
  let beforeToken = untrack(() => detailOf(device));
  let fBefore = untrack(() => de(device)); // what I touched is measured against this: only that is sent (name and type always, the contract requires them)
  let f = $state(untrack(() => de(device))), revision = $state(untrack(() => device.revision)), error = $state(''), busy = $state(false);
  let own = $state.raw<E['Device'] | null>(null), pinVideo = $state('');
  // 1.16: with the video password set, changing IP, MAC or stream without a PIN leaves it «missing»
  const setSecret = (e: E['Device']) => (e.streams ?? []).some((x) => x.secret === 'set');
  let withSecret = $state(untrack(() => setSecret(device)));
  const videoTouches = $derived(withSecret && (JSON.stringify(clean($state.snapshot(is))) !== isAntes || `${video} ${vText.trim()}` !== vBefore));
  const txt = (x: unknown) => JSON.stringify(x);
  /** Each part with its base, mine and the saved one: what I didn't touch is not «mine». */
  type Part = { k: string; name: string; base: unknown; mine: unknown; own: unknown };
  function parts(x: E['Device']): Part[] {
    const fs = $state.snapshot(f) as Record<string, unknown>, fi = $state.snapshot(detail) as Record<string, unknown>, ds = de(x) as Record<string, unknown>, fx = detailOf(x) as Record<string, unknown>;
    return [
      ...Object.keys(fBefore).map((k) => ({ k, name: fieldName(k), base: (fBefore as Record<string, unknown>)[k], mine: fs[k], own: ds[k] })),
      ...Object.keys(beforeToken).map((k) => ({ k, name: fieldName(k), base: (beforeToken as Record<string, unknown>)[k], mine: fi[k], own: fx[k] })),
      { k: 'interfaces', name: fieldName('interfaces'), base: JSON.parse(isAntes), mine: clean($state.snapshot(is)), own: lines(x) },
      { k: 'streams', name: fieldName('streams'), base: vBefore, mine: `${video} ${vText.trim()}`, own: videoText(x) },
    ];
  }
  const touched = (p: Part) => txt(p.mine) !== txt(p.base);
  // Shows what I touched that ended up different from the saved one, and what the other person changed that I didn't touch.
  const different = $derived(own ? parts(own).filter((p) => (touched(p) && txt(p.mine) !== txt(p.own)) || (!touched(p) && txt(p.own) !== txt(p.base))) : []);
  /** A value in the conflict table: the inner part of surveillance or of the network role, in words. */
  const value = (x: unknown): string => Array.isArray(x) ? x.map(value).join('; ') || '—' : (x && typeof x === 'object' ? Object.entries(x).filter(([, v]) => v != null && v !== false && v !== '').map(([k, v]) => (v === true ? fieldName(k) : `${fieldName(k)}: ${String(v)}`)).join(', ') : String(x ?? '')) || '—';

  async function save(ev: SubmitEvent) {
    ev.preventDefault();
    const l = clean($state.snapshot(is)), changed = JSON.stringify(l) !== isAntes;
    error = changed ? review(l) : '';
    let streams = null as E['Stream'][] | null;
    const v = `${video} ${vText.trim()}` !== vBefore ? buildStreams(video, vText) : null; // not sent unless touched
    if (typeof v === 'string') error = v; else streams = v;
    // Only what changed: what is not sent stays as it is.
    const fi = $state.snapshot(detail), touched = Object.fromEntries(Object.entries(fi).filter(([k, x]) => JSON.stringify(x) !== JSON.stringify(beforeToken[k as keyof typeof beforeToken])));
    if (!error && 'documents' in touched && fi.documents.some((d) => !d.title.trim() || !d.value.trim() || (d.type === 'link' && !link(d.value.trim())))) error = tr('devices.eachLinkNoteNeeds');
    if (error) return;
    busy = true;
    try {
      await request(api.PATCH('/devices/{device}', { params: { path: { device: device.id }, ...(videoTouches && pinVideo ? { header: { 'X-Pin': pinVideo } } : {}) }, body: { revision, changes: { ...Object.fromEntries(Object.entries($state.snapshot(f)).filter(([k, x]) => k === 'name' || k === 'type' || txt(x) !== txt(fBefore[k as keyof typeof fBefore]))) as { name: string; type: string }, ...touched, ...(changed ? { interfaces: l.map((i) => ({ mac: i.mac, ipMode: i.ipMode, expectedIp: i.expectedIp || null })) } : {}), ...(streams ? { streams } : {}) } } }));
      refresh('inventory');
      ui.notify(tr('devices.saved'));
      onClose();
    } catch (x) {
      if (x instanceof Failure && x.state === 409) {
        try { own = await request(api.GET('/devices/{device}', { params: { path: { device: device.id } } })); } catch (y) { ui.failed(y); }
      } else error = x instanceof Failure ? x.message : tr('devices.somethingWentWrong');
    } finally { busy = false; }
  }
  /** The new base is what was saved: the old one no longer tells what I touched. */
  function rebase(x: E['Device']) { fBefore = de(x); beforeToken = detailOf(x); isAntes = JSON.stringify(lines(x)); vBefore = videoText(x); withSecret = setSecret(x); revision = x.revision; }
  function take() { if (own) { f = de(own); detail = detailOf(own); video = videoOf(own.streams); vText = write(own.streams); is = lines(own); rebase(own); own = null; } }
  /** Mine on top only where I touched; the rest stays as the other person saved it (and name and type, always sent, revert nothing of theirs). */
  function over() {
    if (!own) return;
    const x = own, l = parts(x).filter((p) => !touched(p)).map((p) => p.k), ds = de(x), fx = detailOf(x);
    for (const k of l) {
      if (k in ds) (f as Record<string, unknown>)[k] = structuredClone((ds as Record<string, unknown>)[k]);
      else if (k in fx) (detail as Record<string, unknown>)[k] = structuredClone((fx as Record<string, unknown>)[k]);
      else if (k === 'interfaces') is = lines(x);
      else if (k === 'streams') { video = videoOf(x.streams); vText = write(x.streams); }
    }
    rebase(x); own = null;
  }
</script>

<Dialog open title={tr('devices.edit', { name: device.name })} {onClose} width="46rem">
  {#if own}
    <p>{tr('devices.someoneSavedWhileWere')}</p>
    <table class="table"><thead><tr><th>{tr('devices.field')}</th><th>{tr('devices.yours')}</th><th>{tr('devices.savedVersion')}</th></tr></thead><tbody>{#each different as p (p.k)}<tr><td>{p.name}</td><td>{touched(p) ? value(p.mine) : tr('devices.untouched')}</td><td>{value(p.own)}</td></tr>{:else}<tr><td colspan="3" class="dim">{tr('devices.dataIdenticalMonitoringRole')}</td></tr>{/each}</tbody></table>
    <div class="dialog-footer"><button class="button" onclick={take}>{tr('devices.useSavedVersion')}</button><button class="button main" onclick={over}>{tr('devices.keepMine')}</button></div>
  {:else}
    <form onsubmit={save}>
      <div class="fields">
        <label class="label">{tr('devices.name')} <input class="field" bind:value={f.name} required maxlength="40" /></label>
        <label class="label">{tr('devices.type')} <select class="field" bind:value={f.type}>{#each [...new Set([f.type, ...(cat.data?.types ?? [])])] as t (t)}<option value={t}>{typeName(t)}</option>{/each}</select></label>
        <label class="label">{tr('devices.model')} <input class="field" bind:value={f.model} maxlength="60" /></label>
        <label class="label">{tr('devices.owner')} <input class="field" bind:value={f.owner} maxlength="40" /></label>
        <label class="label">{tr('devices.monitored')} <select class="field" bind:value={f.monitoring.type}><option value="ping">{tr('devices.ping')}</option><option value="tcp">{tr('devices.tcpPort')}</option><option value="source">{tr('devices.ownSource')}</option><option value="none">{tr('devices.notMonitored')}</option></select></label>
        {#if f.monitoring.type === 'tcp'}<label class="label">{tr('devices.port')} <input class="field" type="number" min="1" max="65535" bind:value={f.monitoring.port} required /></label>{/if}
        <VideoFields bind:video bind:text={vText} original={videoOf(device.streams)} />
        <RoleFields bind:role={f.networkRole} />
        <label class="label width">{tr('devices.notes')} <textarea class="field" rows="2" bind:value={f.notes}></textarea></label>
      </div>
      <div class="checkboxes">
        <label class="checkbox"><input type="checkbox" bind:checked={f.monitoring.offOnPurpose} /> {tr('devices.switchedOffPurpose')}</label>
        <label class="checkbox"><input type="checkbox" bind:checked={f.monitoring.quality} /> {tr('devices.measureLatencyPacketLoss')}</label>
        <label class="checkbox"><input type="checkbox" bind:checked={f.networkRole.presence} /> {tr('devices.countsPresence')}</label>
        <label class="checkbox"><input type="checkbox" bind:checked={f.networkRole.fixedPoint} /> {tr('devices.fixedPointCalibrateDistance')}</label>
        <label class="checkbox"><input type="checkbox" bind:checked={f.networkRole.syslogSender} /> {tr('devices.sendsSyslog')}</label>
      </div>
      <DetailFields bind:f={detail} />
      <fieldset>
        <legend>{tr('devices.interfaces')}</legend>
        {#each is as i, k (k)}
          <div class="interface">
            <label class="label">{tr('devices.mac')} <input class="field mono" bind:value={i.mac} spellcheck="false" autocapitalize="none" placeholder="00:00:5e:00:53:…" /></label>
            <label class="label">{tr('devices.ipMode')} <select class="field" bind:value={i.ipMode}>{#each MODES as [v, t] (v)}<option value={v}>{t}</option>{/each}</select></label>
            <label class="label">{tr('devices.expectedIp')} <input class="field mono" bind:value={i.expectedIp} inputmode="decimal" placeholder={tr('devices.any')} /></label>
            <button type="button" class="button icon floorPlan" aria-label={tr('devices.removeInterface', { mac: i.mac || tr('devices.new') })} onclick={() => is.splice(k, 1)}><Icon n="trash" t={18} /></button>
          </div>
        {/each}
        <button type="button" class="button small" onclick={() => is.push({ mac: '', ipMode: 'dhcp', expectedIp: '' })}><Icon n="more" t={16} /> {tr('devices.addInterface')}</button>
        <p class="note">{tr('devices.macDeviceIdentityChanging')}</p>
      </fieldset>
      <p class="label">{tr('devices.icon')}</p>
      <div class="row icons">{#each cat.data?.icons ?? [] as i (i)}<button type="button" class="button icon small" aria-label={typeName(i)} aria-pressed={f.icon === i} onclick={() => (f.icon = i)}><Icon n={i} /></button>{/each}</div>
      {#if error}<p class="field-error" role="alert">{error}</p>{/if}
      {#if videoTouches}<p class="note" id="aviso-video"><Icon n="warning" t={16} /> {tr('devices.changedIpMacStream')}</p><label class="label">{tr('devices.pinKeepPasswordOptional')} <input class="field" type="password" inputmode="numeric" autocomplete="off" aria-describedby="aviso-video" bind:value={pinVideo} /></label>{/if}
      <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('devices.cancel')}</button><button class="button main" disabled={busy || !f.name.trim()}>{tr('devices.save')}</button></div>
    </form>
  {/if}
</Dialog>

<style>
  .fields { display: grid; grid-template-columns: 1fr 1fr; gap: 1rem 1.4rem; } .width { grid-column: 1 / -1; } .checkboxes { display: grid; grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr)); margin: 0.8rem 0; } .icons { gap: 0.35rem; margin-top: -0.5rem; }
  fieldset { margin: 0.6rem 0 1.2rem; padding: 1rem 0 0; border: 0; border-top: 1px solid var(--edge); } legend { float: left; width: 100%; font: 500 1.02rem var(--headings); margin-bottom: 0.8rem; } .interface { clear: both; display: grid; grid-template-columns: 1.3fr 1.2fr 1fr auto; align-items: end; gap: 0.8rem; margin-bottom: 0.8rem; } .note { margin: 0.7rem 0 0; font-size: 0.82rem; color: var(--t3); }
  @media (max-width: 560px) { .interface { grid-template-columns: 1fr auto; } .interface label { grid-column: 1; } .interface button { grid-column: 2; grid-row: 1; } .fields { grid-template-columns: minmax(0, 1fr); } }
</style>
