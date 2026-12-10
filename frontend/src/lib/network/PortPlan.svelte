<script lang="ts">
  // Un plan aplicado: renglón por renglón cómo quedó, qué falta pegar, y qué se puede ahora.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { progress, stepOf } from '#lib/state/progress.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { moment } from '#lib/format';
  import Copy from '#lib/components/Copy.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { check, acceptPlan, undo, on, revert } from './requestPlan';
  let { p }: { p: E['PlanState'] } = $props();
  type R = E['PlanLine'];
  const HOW: Record<R['result'], { icon: string; says: () => string; class: string }> = {
    outcome: { icon: 'ok', says: () => tr('network.done'), class: 't-ok' }, pending: { icon: 'clock', says: () => tr('network.pending'), class: 'dim' }, not_applied: { icon: 'down', says: () => tr('network.didntStick'), class: 'down-t' },
    undone: { icon: 'behind', says: () => tr('network.undone'), class: 'warning-t' }, missing: { icon: 'warning', says: () => tr('network.missing'), class: 'warning-t' }, different: { icon: 'warning', says: () => tr('network.different'), class: 'warning-t' }, unknown: { icon: 'unknown', says: () => tr('network.unknown'), class: 'dim' },
  };
  const ODD = HOW.unknown; // uno que aún no se conoce
  const running = $derived(p.phase === 'in_progress');
  const missing = $derived(p.lines.filter((r) => r.doneBy === 'manual' && r.result !== 'outcome').map((r) => r.what));
  const byOn = $derived(p.lines.some((r) => r.id === 'on' && r.result === 'pending'));
  const bad = $derived(p.phase === 'failed' || p.phase === 'review');
  const not = (what: E['PlanState']['cannot'][number]['what']) => p.cannot.find((x) => x.what === what);
  // Solo lo detiene que falte comprobar lo pegado: se puede de todos modos, con su aviso.
  const toWeigh = $derived(not('on')?.texts?.reason?.key === 'error.plan.missing_check' && p.phase === 'done' && byOn);
  const sends = $derived(session.can('applyPlan'));
  let reading = $state(false);
  async function checks() { reading = true; await ui.attempt(() => check(p)); reading = false; }
  const PHASE: Record<string, readonly [string, string]> = { in_progress: ['clock', 'dim'], done: ['ok', 't-ok'], undone: ['warning', 'warning-t'], failed: ['down', 'down-t'], review: ['warning', 'warning-t'] };
  const phase = $derived(Object.hasOwn(PHASE, p.phase) ? PHASE[p.phase]! : (['warning', 'warning-t'] as const)); // una que aún no se conoce pide atención, no tranquiliza
</script>

<p class="phase {phase[1]}" class:strong={bad && !p.closed} role={bad ? 'status' : undefined}><Icon n={phase[0]} t={20} /> <b>{running ? stepOf(p) || tr('network.applying') : p.detail}</b> <span class="dim">{moment(p.start)}{p.who ? ` · ${p.who}` : ''}</span></p>
{#if p.closed}<p class="note"><Icon n="ok" t={16} /> {tr('network.goodGiven', { when: moment(p.closed) })}</p>{/if}
<div class="box-table"><table class="table tiles">
  <thead><tr><th>{tr('network.line')}</th><th>{tr('network.done2')}</th><th>{tr('network.before')}</th><th>{tr('network.after')}</th><th>{tr('network.result')}</th></tr></thead>
  <tbody>{#each p.lines as r (r.id)}{@const c = HOW[r.result] ?? ODD}{@const goes = running && p.line === r.id}<tr class:goes>
    <td class="main">{r.what}</td><td data-e={tr('network.done2')}>{r.doneBy === 'tonatiuh' ? tr('network.tonatiuh') : tr('network.your')}</td>
    <td data-e={tr('network.before')}><code>{r.before ?? '—'}</code></td><td data-e={tr('network.after')}><code>{r.after}</code></td>
    <td data-e={tr('network.result')}><span class="how {c.class}"><Icon n={goes ? 'clock' : c.icon} t={16} /> {goes ? tr('network.applying') : c.says()}{#if r.read}<small>{tr('network.there', { read: r.read })}</small>{/if}{#if r.when}<small>{moment(r.when)}</small>{/if}</span></td>
  </tr>{/each}</tbody>
</table></div>

{#if p.copy.length && !running}
  <h3>{tr('network.stillPaste')}</h3>
  <p class="dim">{tr('network.pasteSwitchConsoleUse')}</p>
  <Copy text={p.copy.join('\n')} name={tr('network.stillPaste')} />
{/if}
{#if sends && !running && !p.closed}
  <div class="do">
    {#each ['check', 'on', 'undo'] as const as what (what)}
      {@const n = not(what)}
      {@const yes = p.can.includes(what)}
      {#if yes || (n && !bad)}<div>
        {#if what === 'check'}<button class="button" class:main={yes && missing.length > 0} disabled={!yes || reading} onclick={checks} aria-describedby="no-{what}"><Icon n="search" t={18} /> {reading ? tr('network.loading') : tr('network.check')}</button>
        {:else if what === 'on'}<button class="button" class:main={yes} class:danger={!yes && toWeigh} disabled={(!yes && !toWeigh) || !!progress.reason} onclick={() => on(p, !yes, missing)} aria-describedby="no-{what}">{!yes && toWeigh ? tr('network.turnAnyway') : tr('network.turnPort')}</button>
        {:else}<button class="button danger" disabled={!yes || !!progress.reason} onclick={() => undo(p)} aria-describedby="no-{what}"><Icon n="behind" t={18} /> {tr('network.undo')}</button>{/if}
        <p class="note" id="no-{what}">{n ? n.reason : progress.reason ?? ''}</p>
      </div>{/if}
    {/each}
    {#if p.can.includes('revert')}<div><button class="button danger" disabled={!!progress.reason} onclick={() => revert(p)}><Icon n="behind" t={18} /> {tr('network.revert')}</button><p class="note">{tr('network.triesAgainCheckingEach')}</p></div>{/if}
    {#if p.can.includes('acceptPlan')}<div><button class="button" onclick={() => acceptPlan(p)}><Icon n="ok" t={18} /> {tr('network.accept')}</button><p class="note">{tr('network.closesPlanAnotherOne')}</p></div>{/if}
  </div>
{/if}
{#if p.reverse.length && !running}
  <details class="collapsible"><summary>{tr('network.howPutBackWhat')}</summary><p class="dim">{tr('network.appDoesntUndoWhat')}</p><Copy text={p.reverse.join('\n')} name={tr('network.howPutBackWhat')} /></details>
{/if}

<style>
  .phase { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; margin: 0 0 1rem; } .strong { padding: 0.8rem 1rem; border: 1px solid #6b352d; } .phase b { font-weight: 500; color: var(--t1); } .phase .dim { font-size: 0.85rem; }
  code { font: 400 0.85rem var(--mono); overflow-wrap: anywhere; } .how { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { flex-basis: 100%; color: var(--t3); font-size: 0.8rem; } .goes td { background: var(--velo); }
  h3 { margin: 2rem 0 0.5rem; } .do { display: flex; flex-wrap: wrap; gap: 1rem 1.6rem; margin: 1.6rem 0; } .do > div { max-width: 20rem; } details { margin-top: 1rem; }
</style>
