<script lang="ts">
  // Add device: find the brand and model → what you'll see, what you won't, its level and steps → the connector form with «Test connection». ?connector= edits one already set up. Read-only: writes stay in their files.
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { num } from '#lib/format';
  import { applies, buildBlock, failure, itemFaults, itemSecrets, otherDestination, rowKept, rowsOf, rowsValue, valuesOf, type Failure as FieldFailure, type Items, type Row, type Value } from '#lib/devices/connectors';
  import { SOURCE } from '#lib/operations/names';
  import Icon from '#lib/components/Icon.svelte';
  import Letters from '#lib/motion/Letters.svelte';
  import { language } from '#lib/language/language.svelte';
  import { CONNECTOR } from '#lib/network/controllers';
  import { say } from '#lib/language/serverTexts';
  import { guideLink, repoGuideLink, type DocsBases } from '#lib/help';
  import { anyBrand, find, webUrl, words, GENERIC_GUIDE, type Entry, type Level } from '#lib/devices/catalog';

  const can = session.can('setConnectorBlock');
  const rT = can ? use('connector-types', () => request(api.GET('/connectors/types'))) : null;
  const rB = can ? use('connector-blocks', () => request(api.GET('/connectors/blocks')), 'connectors') : null;
  const editing = page.url.searchParams.get('connector') ?? '';
  let id = $state(editing), step = $state(editing ? 2 : 0), entry = $state<Entry | null>(null), q = $state(''), moved = false;
  const rD = can ? use('supported-devices', () => request(api.GET('/connectors/devices'))) : null;
  // Guide and report addresses come from the core (a development build has none: then only the steps, which are already here).
  const rA = can ? use('about', () => request(api.GET('/settings/about'))) : null;
  const links = $derived<Partial<E['About']>>(rA?.data ?? {});
  const found = $derived(find(rD?.data ?? [], q)), searching = $derived(words(q).length > 0);
  const guide = (g: string) => guideLink(links as DocsBases, g, language.current), report = $derived(webUrl(links.deviceReportUrl));
  const generic = $derived(guide(GENERIC_GUIDE)), entryGuide = $derived(entry ? guide(entry.guide) : null);
  // With a site, also the guide in the repository: a fork may have published no site (audit 0.5 W8).
  const inRepo = (g: string) => repoGuideLink(links as DocsBases, g, language.current);
  const genericRepo = $derived(inRepo(GENERIC_GUIDE)), entryRepo = $derived(entry ? inRepo(entry.guide) : null);
  // Cameras are added one by one as devices (their account goes with each one); syslog needs nothing here but its sender marked.
  const CAMERAS = ['tapo', 'dahua', 'onvif', 'rtsp'];
  const addCamera = (e: Entry) => `/devices/new?${new URLSearchParams({ video: e.connector, ...(anyBrand(e) ? {} : { model: e.brand }) })}`;
  const named = (e: Entry) => `${anyBrand(e) ? tr('devices.anyBrand') : e.brand} · ${e.family}`;
  const LEVEL: Record<Level, () => string> = { hardware: () => tr('devices.levelHardware'), vendor_software: () => tr('devices.levelVendorSoftware'), recorded: () => tr('devices.levelRecorded'), community: () => tr('devices.levelCommunity') };
  // Each step puts the focus on its heading (or the search box), so a screen reader hears where it landed; not on the first load.
  const lands = (n: HTMLElement) => { if (moved) n.focus(); };
  const go = (to: number) => { moved = true; step = to; };
  // What has nothing to ask (the installer sets it) is not offered.
  const types = $derived((rT?.data ?? []).filter((t) => t.fields.length || t.secrets.length));
  const type = $derived(types.find((t) => t.id === id));
  const saved = $derived(rB?.data?.find((b) => b.id === id));
  let values = $state<Record<string, Value>>({}), secrets = $state<Record<string, string | null | undefined>>({});
  let testResult = $state<E['ConnectorTest'] | null>(null), testing = $state(false), saving = $state(false), error = $state('');
  let paraReady = '';
  // When another type is picked (or the saved one arrives), the fields start over; secrets never come back.
  $effect(() => { const k = `${id}|${!!rB?.data}`; if (type && k !== paraReady) { paraReady = k; values = valuesOf(type, saved?.fields); for (const c of type.fields) if (c.items && !rowsOf(values[c.name] ?? '').length && !c.optional) values[c.name] = '[{}]'; secrets = {}; testResult = null; error = ''; } });
  const title = (t: E['ConnectorType']) => (t.recognizes[0] ? `${t.recognizes[0].brand} · ${t.recognizes[0].model}` : t.id);
  const FAULTS: Record<FieldFailure, () => string> = { missing: () => tr('devices.missing'), ip: () => tr('devices.ipSuch1920'), port: () => tr('devices.number165535Switch'), url: () => tr('devices.addressStartingHttpHttps'), fingerprint: () => tr('devices.sha256Fingerprint64'), mac: () => tr('devices.sixPairsSeparatedSuch'), address: () => tr('devices.nameIpPortSuch'), json: () => tr('devices.isntValidJsonShape'), key: () => tr('devices.itemKeyRule'), tooMany: () => tr('devices.atMost8') };
  // A list with items is asked row by row (audit 0.4 K1): its faults and secrets come from its rows.
  const rows = (c: E['ConnectorField']) => rowsOf(values[c.name] ?? '');
  const faults = $derived(type ? type.fields.map((c) => [c.name, c.items ? (rows(c).length || c.optional ? null : 'missing') : failure(c.type, values[c.name] ?? '', c.optional)] as const).filter(([, f]) => f) : []);
  const rowFaults = $derived(type ? type.fields.flatMap((c) => (c.items ? itemFaults(c.items, rows(c)).map(([i, n, e]) => ({ at: `${c.name}|${i}|${n}`, e })) : [])) : []);
  // Each row keeps its saved secrets while its key still points where it did (verification 0.4 VK8).
  const rowSecrets = $derived(type ? type.fields.flatMap((c) => { const it = c.items, l = rows(c); return it ? itemSecrets(it, l).map((s) => ({ ...s, field: c.name, keep: rowKept(it, l[s.row]!, saved?.fields?.[c.name]) })) : []; }) : []);
  const put = (c: E['ConnectorField'], it: Items, i: number, n: string, v: string) => { const l = rows(c); l[i] = { ...l[i], [n]: v }; values[c.name] = rowsValue(it, l).replace(/^\[\]$/, ''); };
  const keep = (c: E['ConnectorField'], it: Items, l: Row[]) => (values[c.name] = l.length ? rowsValue(it, l) : '');
  const fault = (c: string, i: number, n: string) => rowFaults.find((x) => x.at === `${c}|${i}|${n}`)?.e;
  // With another target, what was saved doesn't carry over: every secret that was set must be typed again (audit 0.2).
  const other = $derived(!!type && otherDestination(type, values, saved?.fields));
  const set = (n: string, keep = !other) => keep && !!saved?.secrets[n] && secrets[n] === undefined;
  const asks = (s: { name: string; optional: boolean }) => !s.optional || (other && !!saved?.secrets[s.name]);
  const secretMissing = $derived(!!type?.secrets.some((s) => asks(s) && !set(s.name) && !secrets[s.name]) || rowSecrets.some((s) => !set(s.name, s.keep) && !secrets[s.name]));
  const complete = $derived(!!type && !faults.length && !rowFaults.length && !secretMissing);
  const block = () => buildBlock(type!, values, secrets);
  const choose = (t: string) => { id = t; go(2); };
  const open = (e: Entry) => { entry = e; go(1); };
  // Any change makes the previous test stale.
  $effect(() => { void JSON.stringify(values); void JSON.stringify(secrets); testResult = null; });

  async function runTest() {
    testing = true; error = '';
    try { testResult = await request(api.POST('/connectors/{connector}/test', { params: { path: { connector: id } }, body: block() })); } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { testing = false; }
  }
  async function save() {
    saving = true; error = '';
    try {
      await request(api.PUT('/connectors/{connector}/block', { params: { path: { connector: id } }, body: block() }));
      refresh('connectors'); refresh('sources');
      ui.notify(tr('devices.savedTonatiuhStartsReading', { name: title(type!) }));
      void goto('/settings/sources');
    } catch (f) { error = f instanceof Failure ? f.message : tr('devices.somethingWentWrong'); } finally { saving = false; }
  }
  const remove = () => (ui.confirms = { title: tr('devices.removeDevice2', { name: title(type!) }), text: type!.factoryDefault ? tr('devices.settingsDeletedGoesBack') : tr('devices.settingsPasswordsDeletedTonatiuh'), button: tr('devices.remove'), danger: true, run: async () => { await request(api.DELETE('/connectors/{connector}/block', { params: { path: { connector: id } } })); refresh('connectors'); refresh('sources'); void goto('/settings/sources'); } });
</script>

{#snippet secret(name: string, label: string, optional: boolean, keep = !other)}
  <div class="secret">
    {#if set(name, keep)}
      <p class="label">{label}</p>
      <p class="row"><span class="chip">{tr('devices.set2')}</span><button type="button" class="button small" onclick={() => (secrets[name] = '')}>{tr('devices.change')}</button><button type="button" class="button small floorPlan" onclick={() => (secrets[name] = null)}>{tr('devices.remove')}</button></p>
    {:else if secrets[name] === null && keep}
      <p class="label">{label}</p>
      <p class="row"><span class="warning-t">{tr('devices.willRemovedSave')}</span><button type="button" class="button small floorPlan" onclick={() => (secrets[name] = undefined)}>{tr('devices.undo')}</button></p>
    {:else}
      <label class="label">{label}{optional ? ` ${tr('devices.optional')}` : ''} <input class="field" type="password" autocomplete="new-password" bind:value={() => secrets[name] ?? '', (v) => (secrets[name] = v)} /></label>
    {/if}
  </div>
{/snippet}

<div class="add">
  <header><a class="link" href="/devices/connectors">{tr('common.appliances')}</a><h1><Letters text={editing ? tr('devices.configureDevice') : tr('devices.addDevice2')} /></h1></header>
  {#if !can}<p class="empty">{tr('devices.onlyAdministratorAddsConfigures')}</p>
  {:else}
    <p class="dim note">{tr('devices.tonatiuhOnlyReadsDevices')}</p>
    {#if step === 0}
      <div class="finder">
        <h2>{tr('devices.whichDevice')}</h2>
        <label class="label search">{tr('devices.searchBrandModel')} <input class="field" type="search" spellcheck="false" autocomplete="off" placeholder={tr('devices.searchExample')} bind:value={q} {@attach lands} /></label>
        <p class="dim count" role="status">{rD?.data && searching ? (found.length ? tr('devices.results', { n: found.length }) : tr('devices.nothingMatches', { q: q.trim() })) : ''}</p>
        {#if rD?.error && !rD.data}<p class="warning-t row" role="alert"><Icon n="warning" t={16} /> <span>{tr('devices.catalogFailed', { error: rD.error.message })} <button class="link" onclick={() => rD.load()}>{tr('common.retry')}</button></span></p>
        {:else if !rD?.data}<p class="dim" role="status">{tr('common.loading2')}</p>{/if}
        <ul class="results options">
          {#each found as e (e.id)}<li><button class="op" onclick={() => open(e)}><b>{named(e)}</b>{#if e.models.some((m) => m !== '*')}<span class="dim">{e.models.join(', ')}</span>{/if}{#if e.connector === 'discovery'}<span class="chip">{tr('devices.discoveryOnly')}</span>{:else if !e.available}<span class="chip">{tr('devices.notAvailable')}</span>{/if}</button></li>{/each}
        </ul>
        {#if rD?.data || rD?.error}
          <section class="none" aria-labelledby="none-h">
            <h3 id="none-h">{tr('devices.notListed')}</h3>
            <p>{tr('devices.notListedText')}</p>
            {#if generic || genericRepo || report}<p class="row">{#if generic}<a class="link" href={generic} target="_blank" rel="noopener noreferrer">{tr('devices.genericGuide')} <span class="viewer-only">{tr('devices.opensNewTab')}</span></a>{/if}{#if genericRepo}<a class="link" href={genericRepo} target="_blank" rel="noopener noreferrer">{tr('devices.guideInRepository')} <span class="viewer-only">{tr('devices.opensNewTab')}</span></a>{/if}{#if report}<a class="link" href={report} target="_blank" rel="noopener noreferrer">{tr('devices.reportDevice')} <span class="viewer-only">{tr('devices.opensNewTab')}</span></a>{/if}</p>{/if}
          </section>
        {/if}
        <details class="all"><summary>{tr('devices.allConnections')}</summary>
          <div class="options">
            {#each types as t (t.id)}<button class="op" aria-pressed={id === t.id} onclick={() => { entry = null; choose(t.id); }}><b>{title(t)}</b><span class="dim">{t.sources.map((f) => SOURCE[f] ?? f).join(', ')}</span>{#if rB?.data?.some((b) => b.id === t.id)}<span class="chip">{tr('devices.alreadyConfigured')}</span>{/if}</button>{/each}
          </div>
        </details>
      </div>
    {:else if step === 1 && entry}{@const e = entry}
      <section class="entry" aria-labelledby="entry-h">
        <h2 id="entry-h" tabindex="-1" {@attach lands}>{named(e)}</h2>
        {#if e.models.some((m) => m !== '*')}<p class="dim">{e.models.join(', ')}</p>{/if}
        <p class="row"><span class="viewer-only">{tr('devices.verificationLevel')}:</span>{#if e.verified}<span class="chip level">{LEVEL[e.verified.level]()}</span><span class="dim">{tr('devices.testedOn', { what: e.verified.testedOn, version: e.verified.tonatiuh })}</span>{:else}<span class="chip level">{tr('devices.notVerified')}</span>{/if}</p>
        {#if CAMERAS.includes(e.connector)}<p class="discovery">{tr('devices.camerasAddedAsDevices')}</p>{:else if e.connector === 'syslog'}<p class="discovery">{tr('devices.syslogNothingHere')}</p>{/if}
        {#if e.connector === 'discovery'}<p class="discovery"><b>{tr('devices.discoveryOnly')}.</b> {tr('devices.discoveryOnlyText')}</p>{/if}
        <div class="sees">
          <div><h3 id="sees-h">{tr('devices.whatYoullSee')}</h3><ul aria-labelledby="sees-h">{#each e.sees as l, i (i)}<li>{l}</li>{/each}</ul></div>
          <div><h3 id="doesnt-h">{tr('devices.whatYouWont')}</h3><ul aria-labelledby="doesnt-h">{#each e.misses as l, i (i)}<li>{l}</li>{/each}</ul></div>
        </div>
        {#if e.steps.length}<h3 id="steps-h">{tr('devices.stepsOnDevice')}</h3><ol aria-labelledby="steps-h">{#each e.steps as l, i (i)}<li>{l}</li>{/each}</ol>{/if}
        {#if e.connector in CONNECTOR}<p><a class="link" href="/network/controllers#c-{e.connector}">{tr('network.seeWhatItReads')}</a></p>{/if}
        {#if entryGuide}<p class="row"><a class="link" href={entryGuide} target="_blank" rel="noopener noreferrer">{tr('devices.fullGuide', { brand: named(e) })} <span class="viewer-only">{tr('devices.opensNewTab')}</span></a>{#if entryRepo}<a class="link" href={entryRepo} target="_blank" rel="noopener noreferrer">{tr('devices.guideInRepository')} <span class="viewer-only">{tr('devices.opensNewTab')}</span></a>{/if}</p>{/if}
        <div class="footer">
          <button class="button floorPlan" onclick={() => go(0)}><Icon n="behind" t={18} /> {tr('devices.back')}</button>
          {#if CAMERAS.includes(e.connector)}<a class="button main" href={addCamera(e)}>{tr('devices.addTheCamera')}</a>
          {:else if e.connector === 'syslog'}<a class="button main" href="/devices">{tr('devices.markSyslogSender')}</a>
          {:else if e.connector !== 'discovery' && e.available && types.some((t) => t.id === e.connector)}<button class="button main" onclick={() => choose(e.connector)}>{tr('devices.setUpConnection')}</button>
          {:else if e.connector !== 'discovery' && !e.available}<span class="dim">{tr('devices.connectionNotHere')}</span>{/if}
        </div>
      </section>
    {:else if step === 2 && type}
      <h2 tabindex="-1" {@attach lands}>{entry ? named(entry) : title(type)}</h2>
      {#if type.reachesInternet}<p class="warning-t row"><Icon n="warning" t={16} /> {tr('devices.oneGoesOutInternet')}</p>{/if}
      <form class="fields" onsubmit={(e) => e.preventDefault()}>
        {#each type.fields as c (c.name)}{@const f = failure(c.type, values[c.name] ?? '', c.optional)}
          {#if c.type === 'yes'}<label class="checkbox width"><input type="checkbox" bind:checked={() => !!values[c.name], (v) => (values[c.name] = v)} /> {c.label}</label>
          {:else if c.items}{@const it = c.items}{@const l = rows(c)}
            <fieldset class="items width"><legend class="label">{c.label}</legend>
              {#each l as row, i (i)}
                <div class="item" role="group" aria-label={tr('devices.switchN', { n: i + 1 })}>
                  {#each it.fields.filter((x) => applies(it, x.when, row)) as x (x.name)}{@const e = fault(c.name, i, x.name)}
                    <div>{#if x.type === 'choice'}<label class="label">{x.label} <select class="field" value={row[x.name] || x.default} onchange={(ev) => put(c, it, i, x.name, ev.currentTarget.value)}>{#each x.choices ?? [] as o (o)}<option value={o}>{o}</option>{/each}</select></label>
                    {:else}<label class="label">{x.label}{x.optional ? ` ${tr('devices.optional')}` : ''} <input class="field mono" spellcheck="false" autocapitalize="none" value={row[x.name] ?? ''} oninput={(ev) => put(c, it, i, x.name, ev.currentTarget.value)} aria-invalid={!!e && e !== 'missing'} /></label>{/if}
                    {#if e && e !== 'missing'}<p class="field-error">{FAULTS[e]()}</p>{/if}</div>
                  {/each}
                  {#each rowSecrets.filter((s) => s.field === c.name && s.row === i) as x (x.name)}{@render secret(x.name, x.label, false, x.keep)}{/each}
                  <p class="width"><button type="button" class="button small floorPlan" onclick={() => keep(c, it, l.filter((_, k) => k !== i))}>{tr('devices.removeSwitch')}</button></p>
                </div>
              {/each}
              {#if l.length < 8}<button type="button" class="button small" onclick={() => keep(c, it, [...l, {}])}>{tr('devices.addSwitch')}</button>{/if}
            </fieldset>
          {:else if c.type === 'list' || c.type === 'map' || c.type === 'fields'}
            <label class="label width">{c.label}{c.optional ? ` ${tr('devices.optional')}` : ''} <textarea class="field mono" rows="3" spellcheck="false" bind:value={() => String(values[c.name] ?? ''), (v) => (values[c.name] = v)} aria-invalid={!!f && String(values[c.name] ?? '').trim() !== ''}></textarea></label>
            {#if f && String(values[c.name] ?? '').trim()}<p class="field-error width">{FAULTS[f]()}</p>{/if}
          {:else}
            <div><label class="label">{c.label}{c.optional ? ` ${tr('devices.optional')}` : ''} <input class="field mono" spellcheck="false" autocapitalize="none" bind:value={() => String(values[c.name] ?? ''), (v) => (values[c.name] = v)} aria-invalid={!!f && String(values[c.name] ?? '').trim() !== ''} /></label>
            {#if f && f !== 'missing'}<p class="field-error">{FAULTS[f]()}</p>{/if}</div>
          {/if}
        {/each}
        {#each type.secrets as s (s.name)}{@render secret(s.name, s.label, s.optional && !asks(s))}{/each}
      </form>
      {#if (other && type.secrets.some((s) => saved?.secrets[s.name])) || rowSecrets.some((s) => !s.keep && saved?.secrets[s.name])}<p class="warning-t row" role="status"><Icon n="warning" t={16} /> {tr('devices.whereConnectsChangedType')}</p>{/if}
      <p class="dim">{tr('devices.passwordsKeysStoredEncrypted')}</p>

      <section class="test" aria-live="polite">
        <button class="button" disabled={!complete || testing} onclick={runTest}><Icon n="network" t={18} /> {testing ? tr('devices.testing2') : tr('devices.testConnection')}</button>
        {#if testResult?.ok}
          <p class="t-ok">{tr('devices.readFine', { time: `${num(testResult.durationMs / 1000, 1)} s` })}</p>
          <ul>{#each testResult.read as l (l.source)}<li><b>{SOURCE[l.source] ?? l.source}</b>{l.count != null ? `: ${num(l.count)}` : ''}{l.version ? ` · ${tr('devices.version', { version: l.version })}` : ''}</li>{/each}</ul>
        {:else if testResult}<p class="field-error" role="alert">{tr('devices.couldntRead', { error: testResult.error ?? tr('devices.somethingWentWrong') })}</p>{/if}
        {#each testResult?.unknowns ?? [] as k (k)}<p class="warning-t row"><Icon n="lock" t={16} /> {say({ key: `network.unknown.${k}`, data: {} }) ?? k}</p>{/each}
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
      </section>

      <div class="footer">
        {#if editing && saved}<button class="button floorPlan danger" onclick={remove}>{tr('devices.removeDevice')}</button>{:else if !editing}<button class="button floorPlan" onclick={() => go(entry ? 1 : 0)}><Icon n="behind" t={18} /> {tr('devices.back')}</button>{/if}
        <span class="row">{#if complete && !testResult?.ok}<span class="dim">{tr('devices.notTested')}</span>{/if}<button class="button main" disabled={!complete || saving} onclick={save}>{saving ? tr('devices.saving') : tr('devices.save')}</button></span>
      </div>
    {:else if step === 2 && rT?.data && rB?.data}<p class="empty">{tr('devices.deviceCantConfigured')}</p>{/if}
  {/if}
</div>

<style>
  .add { max-width: 68rem; margin: 0 auto; padding-top: clamp(1.6rem, 4vh, 3rem); } header { display: grid; gap: 0.5rem; justify-items: start; margin-bottom: 1rem; }
  .note { margin-bottom: 2rem; max-width: 52rem; } h2 { font-size: 1.7rem; margin-bottom: 1.3rem; font-weight: 300; }
  .options { display: grid; grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr)); gap: 0.9rem; }
  .op { display: grid; gap: 0.3rem; justify-items: start; padding: 1.1rem 1.2rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); corner-shape: bevel; background: var(--bg-1); text-align: left; cursor: pointer; font-size: 0.9rem; } .op b { font: 400 1.1rem var(--headings); } .op:hover, .op[aria-pressed='true'] { border-color: var(--metal); }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.1rem 1.6rem; margin-bottom: 1rem; } .width { grid-column: 1 / -1; } .secret p { margin: 0 0 0.4rem; } .secret .row { gap: 0.6rem; align-items: center; }
  .test { display: grid; gap: 0.7rem; justify-items: start; margin: 1.6rem 0; padding: 1.2rem 0; border-top: 1px solid var(--edge); } .test ul { margin: 0; }
  .footer { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding-top: 1.4rem; border-top: 1px solid var(--edge); } .footer .row { gap: 1rem; align-items: center; margin-left: auto; }
  .search { display: grid; gap: 0.4rem; max-width: 34rem; } .count { min-height: 1.4em; margin: 0.6rem 0; } .results { list-style: none; padding: 0; margin: 0 0 2rem; } .results .op { width: 100%; height: 100%; }
  .none { padding: 1.2rem 0; border-top: 1px solid var(--edge); max-width: 52rem; } .none .row { gap: 1.4rem; flex-wrap: wrap; } .all { margin-top: 1rem; } .all summary { cursor: pointer; margin-bottom: 1rem; }
  .entry h2 { margin-bottom: 0.4rem; } .entry h3 { font-size: 1.1rem; margin: 1.2rem 0 0.5rem; } .discovery { max-width: 52rem; padding: 0.9rem 1.1rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); }
  .entry ol, .entry ul { padding-left: 1.4rem; } .entry ol { list-style: decimal; } .entry ul { list-style: disc; } .entry li { margin: 0.2rem 0; }
  .items { display: grid; gap: 1rem; border: 0; padding: 0; margin: 0; } .item { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0.9rem 1.6rem; padding: 1rem 1.1rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); } .item p { margin: 0; }
  .sees { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 1.6rem; } .entry .footer { margin-top: 1.6rem; }
  @media (max-width: 620px) { .fields, .sees, .item { grid-template-columns: minmax(0, 1fr); } }
</style>
