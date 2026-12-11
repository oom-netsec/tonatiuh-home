// The switch actions (contract/actions.yaml): what they say and how they are requested.
import { tr } from '#lib/language/language.svelte';
import { api, Failure, request, type E } from '#lib/api/client';
import { ui } from '#lib/state/ui.svelte';
import { refresh } from '#lib/state/resource.svelte';
import { ACTION, progress, result } from '#lib/state/progress.svelte';
import { live } from '#lib/state/live.svelte';
import { fromSw } from './switches';
import { cableLines } from './cable';

export type Name = E['Action']['action'];
export const TEXT: Record<Name, { name: string; what: string; danger?: boolean }> = {
  off: { get name() { return ACTION.off; }, get what() { return tr('network.shutsDownPortWhatever'); }, danger: true },
  on: { get name() { return ACTION.on; }, get what() { return tr('network.bringsPortBackUp'); } },
  bounce: { get name() { return ACTION.bounce; }, get what() { return tr('network.shutsDownPortWaits'); }, danger: true },
  description: { get name() { return ACTION.description; }, get what() { return tr('network.changesPortDescriptionSwitch'); } },
  vlan: { get name() { return ACTION.vlan; }, get what() { return tr('network.changesPortAccessVlan'); } },
  poe_off: { get name() { return ACTION.poe_off; }, get what() { return tr('network.cutsPowerConnectedDevice'); }, danger: true },
  poe_on: { get name() { return ACTION.poe_on; }, get what() { return tr('network.restoresPowerPort'); } },
  poe_restart: { get name() { return ACTION.poe_restart; }, get what() { return tr('network.cutsPowerRestoresConnected'); }, danger: true },
  cable_test: { get name() { return ACTION.cable_test; }, get what() { return tr('network.measuresEachPairHow'); } },
  save: { get name() { return ACTION.save; }, get what() { return tr('network.savesRunningConfigurationNext'); } },
};

/** The two menus, always complete and in this order. */
export const QUICK: readonly Name[] = ['on', 'off', 'bounce', 'poe_restart'];
export const CONFIGS: readonly Name[] = ['description', 'vlan', 'poe_on', 'poe_off', 'cable_test'];

/** Why that action can't be done now on that port; null if it can. The core says so. */
export function whyNot(a: Name, d: E['AvailableAction'] | undefined, noList?: string): string | null {
  if (progress.reason) return progress.reason;
  if (!d) return noList ?? tr('network.isntKnownYetWhat');
  if (d.whyNot) return d.whyNot;
  if (d.actions.includes(a)) return null;
  return d.notApplicable?.find((x) => x.action === a)?.reason ?? tr('network.switchDoesntAllowRight');
}
/** Can be requested, but whether the switch allows it is unknown. */
export const uncertain = (a: Name, d: E['AvailableAction'] | undefined) => d?.limited?.find((x) => x.action === a && x.state === 'unchecked')?.reason;

/** A change shows only once the collector reads it again (description and VLAN, every minute) and that has no event of its own: it refreshes with each reading. */
function onDay() {
  refresh('switch');
  const not = live.al('traffic', () => refresh('switch'));
  setTimeout(not, 75_000);
}

/** The 409 says with what; if not, only its message remains. */
function busy(f: Failure) {
  const d = f.detail;
  if (f.code !== 'busy' || typeof d?.id !== 'string' || typeof d.action !== 'string' || !(d.action in ACTION)) return;
  const start = typeof d.start === 'string' ? d.start : new Date().toISOString(), carries = (Date.now() + progress.offset - Date.parse(start)) / 1000;
  progress.arrives({ id: d.id, action: d.action as Name, port: typeof d.port === 'string' ? d.port : null, phase: 'in_progress', before: null, after: null, detail: '', start, end: null, durationS: typeof d.remainingS === 'number' ? Math.max(1, Math.round(carries + d.remainingS)) : undefined });
}

/** `key`: the switch, if it is not the main one. */
export function requestAction(action: Name, port: E['Port'] | null, sw: E['Switch'], available?: E['AvailableAction'], key?: string) {
  const t = TEXT[action], who = port?.port ?? null;
  ui.pin = {
    title: port ? `${t.name}: ${port.port}${port.description ? `, ${port.description}` : ''}` : t.name,
    block: () => progress.reason, text: [t.what, uncertain(action, available)].filter(Boolean).join(' '), button: t.name, danger: t.danger, warning: available?.warning, // the executor requires confirming any action on a port with a warning
    field: action === 'description' ? { label: tr('network.description'), value: port?.description ?? '', type: 'text', max: 64, pattern: /^[\x20-\x7e]{0,64}$/, help: tr('network.up64CharactersNo') }
      : action === 'vlan' ? { label: 'VLAN', value: String(port?.vlan ?? sw.vlans[0] ?? ''), type: 'list', options: sw.vlans.map(String) } : undefined,
    run: async (pin, confirmed, value) => {
      let a: E['ActionState'];
      try {
        a = await progress.send(who ? tr('common.inAction', { action: t.name, port: who }) : t.name, request(api.POST('/actions', { params: { header: { 'X-Pin': pin } }, body: { action, port: port?.port ?? null, value: action === 'description' || action === 'vlan' ? value : null, confirmed, ...fromSw(key) } })), true);
      } catch (f) { if (f instanceof Failure) busy(f); throw f; }
      progress.onEnd(a.id, (x) => {
        if (x.phase === 'done' && action === 'cable_test') ui.result = { title: tr('network.cableTest', { port: who }), lines: cableLines(result(x), (x as { texts?: Parameters<typeof cableLines>[1] }).texts) }; // more to read than the strip holds: it stays until closed
        onDay();
      });
      progress.arrives(a);
    },
  };
}
