<script lang="ts">
  // Export and import. Import takes two steps: the dry run changes nothing; applying asks for the PIN and the dry run's fingerprint.
  import { tick } from 'svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, download, Failure, request, type E } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { date } from '#lib/format';
  import { ACTION } from '#lib/state/progress.svelte';
  import { saysWhen } from '#lib/network/scheduled';
  import { inPort } from '#lib/network/switches';
  import { useSwitches } from '#lib/state/readings';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';

  const sws = useSwitches(); // a scheduled change says which switch it's for: with two, Gi0/9 isn't enough
  let file = $state.raw<E['ImportedFile'] | null>(null);
  let s = $state.raw<E['ImportDryRun'] | null>(null);
  let done = $state.raw<E['ImportResult'] | null>(null);
  let badStreams = $state(''), simulating = $state(false), result = $state<HTMLElement>();
  const OBJ: Record<E['ImportedChange']['object'], string> = $derived({ network: tr('settings.obj_network'), device: tr('settings.obj_device'), link: tr('settings.obj_link'), diagram: tr('settings.obj_diagram'), floor: tr('settings.obj_floor'), layout: tr('settings.obj_layout'), scheduledChange: tr('settings.obj_scheduledChange'), silence: tr('settings.obj_silence') });
  const lists = $derived(s ? ([
    ['add', tr('settings.adds', { n: s.adds.length }), s.adds],
    ['change', tr('settings.changes', { n: s.changes.length }), s.changes],
    ['remove', tr('settings.removes', { n: s.removes.length }), s.removes],
    ['conflicts', tr('settings.conflicts', { n: s.conflicts.length }), s.conflicts],
  ] as const).filter(([, , l]) => l.length) : []);

  const exportValue = () => ui.attempt(() => download('/settings/export', `tonatiuh-${new Date().toISOString().slice(0, 10)}.json`));

  async function choose(ev: Event) {
    const inp = ev.currentTarget as HTMLInputElement, f = inp.files?.[0];
    inp.value = '';
    if (!f) return;
    s = null; done = null; file = null; badStreams = '';
    if (f.size > 8 * 1048576) { badStreams = tr('settings.fileOver8Mb'); return; }
    let a: E['ImportedFile'];
    try { a = JSON.parse(await f.text()); } catch { badStreams = tr('settings.notTonatiuhExportDamaged'); return; }
    if (!a || typeof a !== 'object' || typeof a.format !== 'number') { badStreams = tr('settings.notTonatiuhExportDamaged'); return; }
    if (await simulate(a, false)) file = a;
  }

  /** With or without scheduled changes: what it would do and the fingerprint change, so it runs the dry run again. */
  async function simulate(a: E['ImportedFile'], withIt: boolean) {
    simulating = true; badStreams = '';
    try { s = await request(api.POST('/settings/import/dryRun', { params: { query: withIt ? { scheduledChanges: true } : {} }, body: a })); return true; } catch (x) { if (x instanceof Failure) badStreams = x.message; else ui.failed(x); return false; } finally { simulating = false; }
  }

  function importData() {
    const x = s!, a = file!;
    ui.pin = { title: tr('settings.importFile'), text: tr('settings.addsChangesRemovesBefore', { to: x.adds.length, c: x.changes.length, q: x.removes.length }), button: tr('settings.import'), danger: x.removes.length > 0,
      run: async (pin) => {
        try { done = await request(api.POST('/settings/import', { params: { header: { 'X-Pin': pin } }, body: { fingerprint: x.fingerprint, file: a, scheduledChanges: x.withScheduledChanges } })); } catch (f) {
          if (!(f instanceof Failure && f.code === 'change')) throw f;
          ui.pin = null; // retrying with the same fingerprint would fail again: dry-run again, with the same flag
          if (await simulate(a, x.withScheduledChanges)) badStreams = tr('settings.somethingChangedSinceSimulation');
          return;
        }
        s = null; file = null; ui.pin = null; // close it here: otherwise the dialog returns focus to whatever opened it, which is gone
        await tick(); result?.focus();
      } };
  }
</script>

<Title title={tr('common.exportImport')} />
{#if !session.can('export')}<p class="dim">{tr('settings.onlyAdministratorExportsImports')}</p>
{:else}
  <div class="two">
    <section aria-labelledby="h-exportar">
      <h2 id="h-exportar">{tr('settings.export')}</h2>
      <p>{tr('settings.whatWroteNetworkDevices')}</p>
      <button class="button" onclick={exportValue}><Icon n="download" t={18} /> {tr('settings.export')}</button>
    </section>
    <section aria-labelledby="h-importar">
      <h2 id="h-importar">{tr('settings.import')}</h2>
      <p>{tr('settings.simulatedFirstChangesNothing')}</p>
      <label class="button upload"><Icon n="upload" t={18} /> {tr('settings.chooseFile')}<input class="viewer-only" type="file" accept="application/json,.json" disabled={simulating} onchange={choose} /></label>
      <p role="alert" class="badStreams">{badStreams}</p>
      <div role="status" class="done" tabindex="-1" bind:this={result}>{#if done}<p>{tr('settings.importedAddedChangedRemoved', { to: done.added, c: done.changed, q: done.removed, p: done.scheduledChanges, before: done.before })}</p>{#each done.notices ?? [] as x, i (i)}<p class="warning">{x.message}{#if (x.texts as Record<string, { key: string }> | undefined)?.message?.key === 'import.warning.to_confirm'} <a href="/network/scheduled-changes">{tr('settings.goScheduledChanges')}</a>{/if}</p>{/each}{/if}</div>
    </section>
  </div>
  {#if s}
    <section class="dryRun" aria-labelledby="h-sim">
      <h2 id="h-sim">{tr('settings.whatWouldDo')}</h2>
      <p class="dim">{tr('settings.exportedTonatiuh', { who: s.since.who, date: date(s.since.exported), version: s.since.version })}</p>
      {#if !lists.length}<p>{tr('settings.fileMatchesWhatToday')}</p>{/if}
      <div class="lists">
        {#each lists as [k, title, l] (k)}
          <div class={k}>
            <h3 id="sim-{k}">{title}</h3>
            <ul aria-labelledby="sim-{k}">
              {#each l as x, i (i)}<li><span class="obj">{OBJ[x.object]}</span> {#if x.scheduledChange}{@const p = x.scheduledChange}<b>{ACTION[p.action as keyof typeof ACTION] ?? p.action} · {inPort(p.port, sws.data?.find((w) => w.key === p.switch)?.name ?? p.switch)}{p.value ? `: ${p.value}` : ''}</b> <span class="chip">{p.enters === 'active' ? tr('settings.comesActive') : tr('settings.comesPendingConfirmation')}</span><br /><span class="dim">{saysWhen(p.when, p.timezone)}</span>{#if p.warning}<br /><span class="warning">{p.warning}</span>{/if}{:else}<b>{x.name}</b>{/if}{#if k === 'change'} <span class="mono dim">{x.fields.join(', ')}</span>{/if}{#if x.message}<br />{x.message}{/if}</li>{/each}
            </ul>
            {#if k === 'remove'}<p class="dim">{tr('settings.devicesRemovesRetiredTheir')}</p>{/if}
          </div>
        {/each}
      </div>
      {#if s.notices.length}<h3 id="sim-avisos">{tr('settings.notices')}</h3><ul aria-labelledby="sim-avisos">{#each s.notices as x, i (i)}<li>{x.message}</li>{/each}</ul>{/if}
      {#if s.scheduledChanges}
        <label class="checkbox"><input type="checkbox" checked={s.withScheduledChanges} disabled={simulating} onchange={async (ev) => { const c = ev.currentTarget; if (!(await simulate(file!, c.checked))) c.checked = s!.withScheduledChanges; }} /> {tr('settings.alsoBringScheduledChanges', { n: s.scheduledChanges })}</label>
        <p class="dim">{tr('settings.theyWriteNetworkWhen')}</p>
      {/if}
      {#if s.conflicts.length}<p class="badStreams" id="sim-no">{tr('settings.conflictsCannotImportedFix')}</p>{/if}
      <button class="button main" disabled={s.conflicts.length > 0 || simulating} aria-describedby={s.conflicts.length ? 'sim-no' : undefined} onclick={importData}>{simulating ? tr('settings.simulating') : tr('settings.import')}</button>
    </section>
  {/if}
{/if}

<style>
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 24rem), 1fr)); gap: 2rem clamp(2rem, 5vw, 5rem); max-width: 72rem; margin-bottom: 2.4rem; }
  section > p { margin-bottom: 1.2rem; } h2 { margin-bottom: 0.8rem; } .upload { position: relative; } .upload:focus-within { outline: 2px solid var(--light); outline-offset: 3px; }
  .badStreams { color: var(--down); margin-top: 1rem; } .badStreams:empty { margin: 0; } .done .warning { margin-top: 0.6rem; color: var(--warning); } .done:empty { margin: 0; padding: 0; border: 0; } .done { margin-top: 1rem; padding: 1rem 1.2rem; border-left: 2px solid var(--metal); background: var(--veil); }
  .dryRun { max-width: 72rem; padding-top: 1.6rem; border-top: 1px solid var(--edge); }
  .lists { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: 1.4rem 2.4rem; margin: 1.2rem 0; }
  h3 { font-size: 1rem; margin: 0 0 0.6rem; } ul { margin: 0 0 0.8rem; padding: 0; list-style: none; display: grid; gap: 0.5rem; } li { overflow-wrap: anywhere; }
  .conflicts h3, .conflicts li { color: var(--down); } li .warning { color: var(--warning); }
  .obj { display: inline-block; min-width: 5.5rem; color: var(--t2); font-size: 0.82rem; text-transform: uppercase; letter-spacing: 0.04em; }
  .checkbox { display: flex; gap: 0.6rem; align-items: center; margin-top: 1.2rem; } .checkbox + p { margin: 0.3rem 0 1.2rem 1.9rem; }
  .dryRun > .button { margin-top: 1rem; }
</style>
