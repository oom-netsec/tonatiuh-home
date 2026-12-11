// What is sent for a port plan: always with a PIN; what was written and read is reported by the plan (`plan` event).
import { tr } from '#lib/language/language.svelte';
import { api, Failure, request, type E } from '#lib/api/client';
import { progress, name, TEMPLATE } from '#lib/state/progress.svelte';
import { refresh } from '#lib/state/resource.svelte';
import { ui } from '#lib/state/ui.svelte';
import { fromSw } from './switches';

type Fields = { description: string | null; vlan: number | null };
const arrived = (x: E['PlanState']) => { progress.arrives(x); refresh('plans'); };
/** If the core says no longer (409), what is offered changed: read it again. */
const send = async (p: E['PlanState'], what: Promise<E['PlanState']>) => {
  try { arrived(await progress.send(name(p), what, true)); } catch (f) { if (f instanceof Failure && f.state === 409) refresh('plans'); throw f; }
};
/** What Tonatiuh did change there: that is what would be reverted. */
const change = (p: E['PlanState'], id: string) => p.lines.some((r) => r.id === id && r.doneBy === 'tonatiuh' && r.result === 'outcome' && r.when !== null && r.before !== r.after);

export function apply(s: E['DryRun'], fields: Fields, onChange: () => void, sw?: string) {
  const name = tr('common.inAction', { action: TEMPLATE[s.template](), port: s.port });
  ui.pin = {
    title: name, text: tr('network.tonatiuhOnlyChangesOwn'), button: tr('network.apply'), danger: s.cuts, warning: s.cuts ? tr('network.mayCutPowerWhat') : null, block: () => progress.reason,
    run: async (pin, confirmed) => {
      try {
        arrived(await progress.send(name, request(api.POST('/network/switch/ports/{port}/plan', { params: { path: { port: s.port }, query: fromSw(sw), header: { 'X-Pin': pin } }, body: { template: s.template, ...fields, fingerprint: s.fingerprint!, confirmed } })), true));
      } catch (f) { if (f instanceof Failure && (f.code === 'change' || f.code === 'no_config')) onChange(); throw f; }
    },
  };
}

/** `anyway`: something of what is pasted is still unverified. */
export function on(p: E['PlanState'], anyway: boolean, missing: string[]) {
  ui.pin = {
    title: `${tr('network.turnPort')}: ${p.port}`, text: tr('network.lastStepWhatConnected'), button: anyway ? tr('network.turnAnyway') : tr('network.turnPort'), danger: anyway, block: () => progress.reason,
    warning: anyway ? tr('network.whatPasteStillUnchecked', { missing: missing.join(', ') }) : null,
    run: (pin, confirmed) => send(p, request(api.POST('/network/plans/{plan}/on', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmed, anyway } }))),
  };
}

export function undo(p: E['PlanState']) {
  ui.pin = {
    title: `${tr('network.undo')}: ${name(p)}`, text: tr('network.putsBackWhatTonatiuh'), button: tr('network.undo'), danger: true, block: () => progress.reason,
    warning: [change(p, 'on') && tr('network.undoingTurnsPortOff'), change(p, 'poe') && tr('network.undoingChangesPortPower')].filter(Boolean).join(' ') || null,
    run: (pin, confirmed) => send(p, request(api.POST('/network/plans/{plan}/undo', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmed } }))),
  };
}

/** A plan whose outcome is unknown, or that couldn't be reverted. */
export function revert(p: E['PlanState']) {
  ui.pin = {
    title: `${tr('network.revert')}: ${name(p)}`, text: tr('network.triesAgainCheckingEach'), button: tr('network.revert'), danger: true, block: () => progress.reason, warning: tr('network.isntKnownHowPort'),
    run: (pin, confirmed) => send(p, request(api.POST('/network/plans/{plan}/revert', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmed } }))),
  };
}

export function acceptPlan(p: E['PlanState']) {
  ui.pin = {
    title: `${tr('network.accept')}: ${name(p)}`, text: tr('network.closesPlanAnotherOne'), button: tr('network.accept'),
    run: async (pin) => {
      try { progress.arrives(await request(api.POST('/network/plans/{plan}/accept', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } } }))); } finally { refresh('plans'); }
    },
  };
}

/** Not closed and with something to revert: that port accepts no other. */
export const unclosed = (p: E['PlanState']) => p.phase !== 'in_progress' && !p.closed && (p.phase === 'failed' || p.phase === 'review' || p.can.includes('undo') || p.can.includes('revert'));

export const check = async (p: E['PlanState']) => { try { arrived(await request(api.POST('/network/plans/{plan}/check', { params: { path: { plan: p.id } } }))); } catch (f) { if (f instanceof Failure && f.state === 409) refresh('plans'); throw f; } }; // on the strip it shows as a task: read the configuration
