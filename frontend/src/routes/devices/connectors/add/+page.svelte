<script lang="ts">
  // «Agregar aparato» (contrato 0.2): qué es → cómo se conecta → probar y guardar. Con ?conector= edita uno que ya está. Solo lectura: las escrituras siguen en sus archivos.
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { refresh, use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { num } from '#lib/format';
  import { buildBlock, failure, otherDestination, valuesOf, type Failure as FieldFailure, type Value } from '#lib/devices/connectors';
  import { SOURCE } from '#lib/operations/names';
  import Icon from '#lib/components/Icon.svelte';
  import Letters from '#lib/motion/Letters.svelte';

  const can = session.can('setConnectorBlock');
  const rT = can ? use('connector-types', () => request(api.GET('/connectors/types'))) : null;
  const rB = can ? use('connector-blocks', () => request(api.GET('/connectors/blocks')), 'connectors') : null;
  const editing = page.url.searchParams.get('connector') ?? '';
  let id = $state(editing), step = $state(editing ? 1 : 0);
  // Lo que no tiene nada que pedir (lo pone el instalador) no se ofrece.
  const types = $derived((rT?.data ?? []).filter((t) => t.fields.length || t.secrets.length));
  const type = $derived(types.find((t) => t.id === id));
  const saved = $derived(rB?.data?.find((b) => b.id === id));
  let values = $state<Record<string, Value>>({}), secrets = $state<Record<string, string | null | undefined>>({});
  let testResult = $state<E['ConnectorTest'] | null>(null), testing = $state(false), saving = $state(false), error = $state('');
  let paraReady = '';
  // Al elegir otro tipo (o al llegar lo guardado), los campos empiezan de nuevo; los secretos nunca vienen.
  $effect(() => { const k = `${id}|${!!rB?.data}`; if (type && k !== paraReady) { paraReady = k; values = valuesOf(type, saved?.fields); secrets = {}; testResult = null; error = ''; } });
  const title = (t: E['ConnectorType']) => (t.recognizes[0] ? `${t.recognizes[0].brand} · ${t.recognizes[0].model}` : t.id);
  const FAULTS: Record<FieldFailure, () => string> = { missing: () => tr('devices.missing'), ip: () => tr('devices.ipSuch1920'), port: () => tr('devices.number165535Switch'), url: () => tr('devices.addressStartingHttpHttps'), fingerprint: () => tr('devices.sha256Fingerprint64'), mac: () => tr('devices.sixPairsSeparatedSuch'), address: () => tr('devices.nameIpPortSuch'), json: () => tr('devices.isntValidJsonShape') };
  const faults = $derived(type ? type.fields.map((c) => [c.name, failure(c.type, values[c.name] ?? '', c.optional)] as const).filter(([, f]) => f) : []);
  // Con otro destino, lo guardado no viaja: cada secreto que estaba puesto se vuelve a escribir (auditoría 0.2).
  const other = $derived(!!type && otherDestination(type, values, saved?.fields));
  const set = (n: string) => !other && !!saved?.secrets[n] && secrets[n] === undefined;
  const asks = (s: { name: string; optional: boolean }) => !s.optional || (other && !!saved?.secrets[s.name]);
  const secretMissing = $derived(!!type?.secrets.some((s) => asks(s) && !set(s.name) && !secrets[s.name]));
  const complete = $derived(!!type && !faults.length && !secretMissing);
  const block = () => buildBlock(type!, values, secrets);
  const choose = (t: string) => { id = t; step = 1; };
  // Cualquier cambio deja vieja la prueba anterior.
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

<div class="add">
  <header><a class="link" href="/devices/connectors">{tr('common.appliances')}</a><h1><Letters text={editing ? tr('devices.configureDevice') : tr('devices.addDevice2')} /></h1></header>
  {#if !can}<p class="empty">{tr('devices.onlyAdministratorAddsConfigures')}</p>
  {:else}
    <p class="dim note">{tr('devices.tonatiuhOnlyReadsDevices')}</p>
    {#if step === 0}
      <h2>{tr('devices.whichDevice')}</h2>
      <div class="options">
        {#each types as t (t.id)}<button class="op" aria-pressed={id === t.id} onclick={() => choose(t.id)}><b>{title(t)}</b><span class="dim">{t.sources.map((f) => SOURCE[f] ?? f).join(', ')}</span>{#if rB?.data?.some((b) => b.id === t.id)}<span class="chip">{tr('devices.alreadyConfigured')}</span>{/if}</button>{/each}
      </div>
    {:else if type}
      <h2>{title(type)}</h2>
      {#if type.reachesInternet}<p class="warning-t row"><Icon n="warning" t={16} /> {tr('devices.oneGoesOutInternet')}</p>{/if}
      <form class="fields" onsubmit={(e) => e.preventDefault()}>
        {#each type.fields as c (c.name)}{@const f = failure(c.type, values[c.name] ?? '', c.optional)}
          {#if c.type === 'yes'}<label class="checkbox width"><input type="checkbox" bind:checked={() => !!values[c.name], (v) => (values[c.name] = v)} /> {c.label}</label>
          {:else if c.type === 'list' || c.type === 'map' || c.type === 'fields'}
            <label class="label width">{c.label}{c.optional ? ` ${tr('devices.optional')}` : ''} <textarea class="field mono" rows="3" spellcheck="false" bind:value={() => String(values[c.name] ?? ''), (v) => (values[c.name] = v)} aria-invalid={!!f && String(values[c.name] ?? '').trim() !== ''}></textarea></label>
            {#if f && String(values[c.name] ?? '').trim()}<p class="field-error width">{FAULTS[f]()}</p>{/if}
          {:else}
            <div><label class="label">{c.label}{c.optional ? ` ${tr('devices.optional')}` : ''} <input class="field mono" spellcheck="false" autocapitalize="none" bind:value={() => String(values[c.name] ?? ''), (v) => (values[c.name] = v)} aria-invalid={!!f && String(values[c.name] ?? '').trim() !== ''} /></label>
            {#if f && f !== 'missing'}<p class="field-error">{FAULTS[f]()}</p>{/if}</div>
          {/if}
        {/each}
        {#each type.secrets as s (s.name)}
          <div class="secret">
            {#if set(s.name)}
              <p class="label">{s.label}</p>
              <p class="row"><span class="chip">{tr('devices.set2')}</span><button type="button" class="button small" onclick={() => (secrets[s.name] = '')}>{tr('devices.change')}</button><button type="button" class="button small floorPlan" onclick={() => (secrets[s.name] = null)}>{tr('devices.remove')}</button></p>
            {:else if secrets[s.name] === null && !other}
              <p class="label">{s.label}</p>
              <p class="row"><span class="warning-t">{tr('devices.willRemovedSave')}</span><button type="button" class="button small floorPlan" onclick={() => (secrets[s.name] = undefined)}>{tr('devices.undo')}</button></p>
            {:else}
              <label class="label">{s.label}{s.optional && !asks(s) ? ` ${tr('devices.optional')}` : ''} <input class="field" type="password" autocomplete="new-password" bind:value={() => secrets[s.name] ?? '', (v) => (secrets[s.name] = v)} /></label>
            {/if}
          </div>
        {/each}
      </form>
      {#if other && type.secrets.some((s) => saved?.secrets[s.name])}<p class="warning-t row" role="status"><Icon n="warning" t={16} /> {tr('devices.whereConnectsChangedType')}</p>{/if}
      <p class="dim">{tr('devices.passwordsKeysStoredEncrypted')}</p>

      <section class="test" aria-live="polite">
        <button class="button" disabled={!complete || testing} onclick={runTest}><Icon n="network" t={18} /> {testing ? tr('devices.testing2') : tr('devices.testConnection')}</button>
        {#if testResult?.ok}
          <p class="t-ok">{tr('devices.readFine', { time: `${num(testResult.durationMs / 1000, 1)} s` })}</p>
          <ul>{#each testResult.read as l (l.source)}<li><b>{SOURCE[l.source] ?? l.source}</b>{l.count != null ? `: ${num(l.count)}` : ''}{l.version ? ` · ${tr('devices.version', { version: l.version })}` : ''}</li>{/each}</ul>
        {:else if testResult}<p class="field-error" role="alert">{tr('devices.couldntRead', { error: testResult.error ?? tr('devices.somethingWentWrong') })}</p>{/if}
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
      </section>

      <div class="footer">
        {#if editing && saved}<button class="button floorPlan danger" onclick={remove}>{tr('devices.removeDevice')}</button>{:else if !editing}<button class="button floorPlan" onclick={() => (step = 0)}><Icon n="behind" t={18} /> {tr('devices.back')}</button>{/if}
        <span class="row">{#if complete && !testResult?.ok}<span class="dim">{tr('devices.notTested')}</span>{/if}<button class="button main" disabled={!complete || saving} onclick={save}>{saving ? tr('devices.saving') : tr('devices.save')}</button></span>
      </div>
    {:else if rT?.data && rB?.data}<p class="empty">{tr('devices.deviceCantConfigured')}</p>{/if}
  {/if}
</div>

<style>
  .add { max-width: 68rem; margin: 0 auto; padding-top: clamp(1.6rem, 4vh, 3rem); } header { display: grid; gap: 0.5rem; justify-items: start; margin-bottom: 1rem; }
  .note { margin-bottom: 2rem; max-width: 52rem; } h2 { font-size: 1.7rem; margin-bottom: 1.3rem; font-weight: 300; }
  .options { display: grid; grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr)); gap: 0.9rem; }
  .op { display: grid; gap: 0.3rem; justify-items: start; padding: 1.1rem 1.2rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: var(--fondo-1); text-align: left; cursor: pointer; font-size: 0.9rem; } .op b { font: 400 1.1rem var(--titulos); } .op:hover, .op[aria-pressed='true'] { border-color: var(--metal); }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.1rem 1.6rem; margin-bottom: 1rem; } .width { grid-column: 1 / -1; } .secret p { margin: 0 0 0.4rem; } .secret .row { gap: 0.6rem; align-items: center; }
  .test { display: grid; gap: 0.7rem; justify-items: start; margin: 1.6rem 0; padding: 1.2rem 0; border-top: 1px solid var(--filo); } .test ul { margin: 0; }
  .footer { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding-top: 1.4rem; border-top: 1px solid var(--filo); } .footer .row { gap: 1rem; align-items: center; margin-left: auto; }
  @media (max-width: 620px) { .fields { grid-template-columns: minmax(0, 1fr); } }
</style>
