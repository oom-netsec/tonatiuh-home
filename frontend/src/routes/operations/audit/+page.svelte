<script lang="ts">
  // Rules over the saved configuration. What isn't known neither adds nor subtracts, and that is said.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { date, ago, moment, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Copy from '#lib/components/Copy.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  import { templatePath } from '#lib/network/templates';
  type H = E['AuditFinding'];
  const r = use('audit', () => request(api.GET('/operations/audit')), 'audit');
  const SEVERITY: readonly H['severity'][] = ['high', 'medium', 'low', 'informational'];
  const SAYS: Record<H['severity'], { icon: string; title: () => string }> = { high: { icon: 'down', title: () => tr('operations.highSeverity') }, medium: { icon: 'warning', title: () => tr('operations.mediumSeverity') }, low: { icon: 'ok', title: () => tr('operations.lowSeverity') }, informational: { icon: 'unknown', title: () => tr('operations.informational2') } };
  const sends = $derived(session.can('silenceFinding'));
  let silence = $state.raw<{ device: string; h: H } | null>(null), reason = $state(''), error = $state(''), busy = $state(false);
  const opens = (device: string, h: H) => { reason = error = ''; silence = { device, h }; };
  async function silences(ev: SubmitEvent) {
    ev.preventDefault();
    const c = silence, m = reason.trim();
    if (!c || busy) return;
    if (m.length < 3) { error = tr('operations.writeWhyLeast3'); return; }
    busy = true;
    try { await request(api.PUT('/operations/audit/{device}/{finding}/silence', { params: { path: { device: c.device, finding: c.h.id } }, body: { reason: m } })); if (silence === c) silence = null; await r.load(); } catch (f) { error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); } finally { busy = false; }
  }
  const hears = (device: string, h: H) => ui.attempt(async () => { await request(api.DELETE('/operations/audit/{device}/{finding}/silence', { params: { path: { device, finding: h.id } } })); await r.load(); }, tr('operations.countsAgain'));
</script>

{#snippet finding(a: E['Audit'], h: H)}
  <li class="h">
    <div class="what"><Icon n={SAYS[h.severity]?.icon ?? 'unknown'} t={18} /><h4>{h.what}</h4><span class="dim">{h.object}</span></div>
    <p class="dim">{h.why}</p>
    {#if h.lines.length}<pre class="lines">{#if h.block && h.lines[0]?.text.trim() !== h.block}<span class="n"></span><span class="dim-very">{h.block}</span>
{/if}{#each h.lines as l (l.n)}<span class="n">{l.n}</span>{l.text}
{/each}</pre>{:else if h.missing}<p class="note"><Icon n="warning" t={16} /> {h.block ? tr('operations.inMissing', { block: h.block }) : tr('operations.lineMissing')}</p>{/if}
    {#if h.silenced}<p class="note">{tr('operations.silenced', { reason: h.silenced.reason, who: h.silenced.who, when: moment(h.silenced.when) })}</p>{/if}
    {#if !h.silenced && h.command.length}<details class="collapsible"><summary>{tr('operations.suggestedCommand')}</summary><Copy text={h.command.join('\n')} name={h.what} /></details>{/if}
    {#if !h.silenced && h.review}<p>{h.review}</p>{/if}
    <div class="row">
      {#if !h.silenced && h.template && h.port}<a class="button small" href={templatePath(h.port, h.template)}>{tr('operations.templateFixes', { template: h.template.toUpperCase() })}</a>{/if}
      {#if sends}{#if h.silenced}<button class="button small floorPlan" onclick={() => hears(a.device, h)}>{tr('operations.stopSilencing')}<span class="viewer-only">: {h.what}, {h.object}</span></button>{:else}<button class="button small floorPlan" onclick={() => opens(a.device, h)}>{tr('operations.silence')}<span class="viewer-only">: {h.what}, {h.object}</span></button>{/if}{/if}
    </div>
  </li>
{/snippet}

<Title title={tr('operations.audit')} note={tr('operations.rulesOverLatestBackup')} />
<Load {r} shape="lines" empty={tr('operations.noDeviceHasRules')}>
  {#snippet children(l)}
    {#each l as a (a.device)}
      {@const live = a.findings.filter((h) => !h.silenced)}
      {@const silent = a.findings.filter((h) => h.silenced)}
      <section>
        <div class="head"><h2>{a.name}</h2><p class="dim">{a.taken ? tr('operations.backup3', { taken: date(a.taken), ago: ago(a.taken) }) : tr('operations.noBackup')}</p></div>
        <dl class="figures">
          <div class="largest"><dt>{tr('operations.score')}</dt><dd>{#if a.rating === null}<span class="no">{a.reason ?? tr('operations.unknown')}</span>{:else}<NumberText v={a.rating} u={tr('operations.of100')} metal />{/if}</dd></div>
          <div><dt>{tr('operations.rulesChecked')}</dt><dd><NumberText v={a.reviewed} u={tr('operations.total', { total: num(a.total) })} /></dd></div>
          <div><dt>{tr('operations.met')}</dt><dd><NumberText v={a.pass} /></dd></div>
          {#each SEVERITY.slice(0, 3) as g (g)}<div><dt>{SAYS[g].title()}</dt><dd><NumberText v={live.filter((h) => h.severity === g).length} /></dd></div>{/each}
        </dl>
        {#each SEVERITY as g (g)}{@const x = live.filter((h) => h.severity === g)}{#if x.length}<h3>{SAYS[g].title()}</h3><ul>{#each x as h (h.id)}{@render finding(a, h)}{/each}</ul>{/if}{/each}
        {#if !live.length && a.rating !== null}<p class="t-ok">{tr('operations.nothingPending')}</p>{/if}
        {#if a.unknown.length}<h3>{tr('operations.unknown')}</h3><p class="dim">{tr('operations.neitherAddsNorSubtracts')}</p><ul>{#each a.unknown as x (x.rule)}<li class="h"><div class="what"><Icon n="unknown" t={18} /><h4>{x.what}</h4></div><p class="dim">{x.reason}</p></li>{/each}</ul>{/if}
        {#if silent.length}<details class="collapsible silent"><summary>{tr('operations.silenced2', { n: silent.length })}</summary><ul>{#each silent as h (h.id)}{@render finding(a, h)}{/each}</ul></details>{/if}
      </section>
    {/each}
  {/snippet}
</Load>

<Dialog open={!!silence} title={tr('operations.silence')} onClose={() => (silence = null)}>
  <form onsubmit={silences}>
    <p class="dim">{silence?.h.what}, {silence?.h.object}. {tr('operations.stopsCountingButDoesnt')}</p>
    <label class="label">{tr('operations.reason')}<input class="field" bind:value={reason} maxlength="200" required autocomplete="off" aria-invalid={!!error} /></label>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={() => (silence = null)}>{tr('common.cancel')}</button><button class="button main" disabled={busy}>{tr('operations.silence')}</button></div>
  </form>
</Dialog>

<style>
  section { margin-bottom: 4rem; } .figures { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 1.2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .largest dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; } .head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.3rem 1.2rem; margin-bottom: 1.2rem; } .head h2, .head p { margin: 0; } h3 { margin: 2.2rem 0 0.4rem; } .no { font-size: 1rem; color: var(--t2); }
  .h { padding: 1rem 0 1.1rem; border-bottom: 1px solid var(--edge); } .what { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.7rem; } .what h4 { margin: 0; font-weight: 500; font-size: 1rem; } .h p { margin: 0.35rem 0; max-width: 60rem; }
  .lines { margin: 0.6rem 0; padding: 0.7rem 0.9rem; border: 1px solid var(--edge-strong); background: #0a0a0c; font: 400 0.84rem/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; } .n { display: inline-block; min-width: 2.6rem; color: var(--t3); user-select: none; } .silent { margin-top: 2rem; }
</style>
