// What was sent to a device: in progress → completed or failed, on every screen.
// The switch runs one action at a time; tasks (backup, live reading, light) run apart and block nobody.
import { tr } from '#lib/language/language.svelte';
import { api, request, type E } from '#lib/api/client';

type Action = E['ActionState'];
type Task = E['Task'];
type Plan = E['PlanState'];
type Block = E['WifiBlockChange'];
type Thing = Action | Task | Plan | Block;
/** `loss`: how it ended is unknown; if its end arrives, that wins. */
export interface Row { id: string; thing: Thing; since: number; carries: number; timeout: number; loss?: boolean }
interface Sent { name: string; action: boolean; since: number }
export const ACTION: Record<Action['action'], string> = { get off() { return tr('common.shutDown'); }, get on() { return tr('common.bringUp'); }, get bounce() { return tr('common.bounceLink'); }, get description() { return tr('common.description'); }, vlan: 'VLAN', get poe_off() { return tr('common.cutPoe'); }, get poe_on() { return tr('common.restorePoe'); }, get poe_restart() { return tr('common.powerCyclePoe'); }, get cable_test() { return tr('common.testCable'); }, get save() { return tr('common.saveSwitch'); } };
export const STEP: Record<NonNullable<Action['step']>, () => string> = { turningOff: () => tr('common.turningOff'), waiting: () => tr('common.waitingFewSeconds'), turningOn: () => tr('common.turning'), waiting_for_link: () => tr('common.waitingLinkComeUp'), measuring: () => tr('common.measuring'), reading: () => tr('common.reading'), saving: () => tr('common.saving') };
const TASK: Record<Task['task'], (name: string) => string> = { backup: (name) => tr('common.backupTask', { name }), read_config: (name) => tr('common.readConfiguration', { name }), light: (name) => tr('common.lightTask', { name }) };
const LIMIT = 300; // the runner cuts it at 4 min: past this, nobody reported and nobody else is blocked
const PLAN_LIMIT = 900; // waits up to 5 min and, if the switch goes silent, keeps trying to revert for another 5
const READS = 1500, REMAINS = 6000, WALL = 30_000, OLD = 60_000, NEW = 5000, ROWS = 4;

export const TEMPLATE: Record<Plan['template'], () => string> = { ap: () => tr('common.template_ap'), pc: () => tr('common.template_pc') };
export const PLAN_STEP: Record<NonNullable<Plan['step']>, () => string> = { applying: () => tr('common.applying'), waiting_for_link: () => tr('common.waitingLinkComeUp'), waiting_for_neighbor: () => tr('common.waitingWhatConnectedCome'), undoing: () => tr('common.puttingEverythingBack'), turningOn: () => tr('common.turning') };
export const isBlock = (c: Thing): c is Block => 'mac' in c;
export const isAction = (c: Thing): c is Action => 'action' in c && !isBlock(c);
export const isPlan = (c: Thing): c is Plan => 'template' in c;
const BLOCK_STEP: Record<NonNullable<Block['step']>, () => string> = { connecting: () => tr('common.openingSessionController'), writing: () => tr('common.writing'), ejecting: () => tr('common.askingDropDevice'), reading: () => tr('common.reading') };
/** Holds the switch: while it runs no other is sent. */
export const busy = (c: Thing) => isAction(c) || isPlan(c);
export const stepOf = (c: Thing) => { const p = c.step, m = (isPlan(c) ? PLAN_STEP : isBlock(c) ? BLOCK_STEP : STEP) as Record<string, () => string>; return p && Object.hasOwn(m, p) ? m[p]!() : ''; }; // one not yet known is not shown
export const name = (c: Thing) => (isPlan(c) ? tr('common.inAction', { action: TEMPLATE[c.template](), port: c.port }) : isBlock(c) ? tr(c.action === 'block' ? 'common.blockWiFi' : 'common.unblockWiFi', { name: c.name ?? c.mac }) : !isAction(c) ? TASK[c.task](c.name) : c.port ? tr('common.inAction', { action: ACTION[c.action], port: c.port }) : ACTION[c.action]);
/** How it ended. Whoever ran it says so in `detail`; if not, what it read before and after. */
export const result = (x: Thing) => x.detail || (isPlan(x) || isBlock(x) ? tr(x.phase === 'done' ? 'common.done' : 'common.didntSayWhy') : x.phase === 'failed' ? tr('common.didntSayWhy') : x.before !== null && x.after !== null && x.before !== x.after ? `${x.before || tr('common.empty')} → ${x.after || tr('common.empty')}` : (x.after ?? tr('common.done')));
const limit = (c: Thing) => (isPlan(c) ? PLAN_LIMIT : LIMIT);

class Progress {
  rows = $state.raw<Row[]>([]);
  /** What was sent from here and the server hasn't answered yet. */
  #sent = $state.raw<Sent[]>([]);
  /** On the wall nobody closes anything: failures also clear on their own. */
  wall = false;
  /** Server clock minus this one, in ms: they can differ. Every heartbeat says it. */
  offset = 0;
  #clock: ReturnType<typeof setInterval> | undefined;
  #deadlines = new Set<ReturnType<typeof setTimeout>>();
  #finishedList: Thing[] = [];
  #faults: string[] = [];
  #onEnd = new Map<string, (x: Action) => void>();

  run = $derived(this.rows.filter((f) => f.thing.phase === 'in_progress'));
  current = $derived(this.run.find((f) => busy(f.thing))?.thing ?? null);
  name = $derived(this.current ? name(this.current) : (this.#sent.find((m) => m.action)?.name ?? null));
  /** What was sent and isn't seen running yet. */
  sending = $derived(this.#sent.filter((m) => !this.rows.some((f) => f.since >= m.since && name(f.thing) === m.name)).map((m) => m.name));
  /** Why another can't be requested; null if it can. */
  reason = $derived(this.name && tr('common.waitFinish', { name: this.name }));

  #now = () => Date.now() + this.offset;
  #carries = (c: Thing) => Math.min(limit(c) + 1, Math.max(0, Math.floor((this.#now() - Date.parse(c.start)) / 1000)));
  #later(ms: number, f: () => void) { const t = setTimeout(() => { this.#deadlines.delete(t); f(); }, ms); this.#deadlines.add(t); }

  /** Something is sent from here: shown until it starts or until it answers. */
  async send<T>(name: string, what: Promise<T>, action = false): Promise<T> {
    const m = { name, action, since: Date.now() };
    this.#sent = [...this.#sent, m];
    try { return await what; } finally { this.#sent = this.#sent.filter((x) => x !== m); }
  }

  #finish = (id: string) => this.#finishedList.find((x) => x.id === id);

  /** Something about it arrived: by event, by the summary or because we asked. */
  arrives(x: Thing) {
    if (isPlan(x) && x.closed) return this.remove(x.id); // accepted: it no longer needs attention, on any screen
    const finished = this.#finish(x.id);
    // A plan runs again with the same id and a new start: enable and undo come after apply.
    if (finished && (!isPlan(x) || x.start === finished.start)) return;
    if (finished) this.#finishedList = this.#finishedList.filter((y) => y !== finished);
    if (x.phase !== 'in_progress') return this.#ends(x);
    let there = this.rows.find((f) => f.id === x.id);
    if (there && finished) { this.remove(x.id); there = undefined; }
    if (there?.loss && there.carries > limit(there.thing)) return; // past the cap: only its end is believed
    if (there) this.#changes(x.id, (f) => ({ ...f, loss: false, thing: { ...f.thing, ...x, step: x.step ?? f.thing.step, durationS: x.durationS ?? f.thing.durationS, who: x.who ?? f.thing.who } as Thing }));
    else this.#put({ id: x.id, thing: x, since: Date.now(), carries: this.#carries(x), timeout: 0 });
    this.#clock ??= setInterval(() => this.#tic(), 1000);
  }

  /** What is running according to the server: it wins over what was assumed. */
  summary(r: E['Summary']) {
    if (r.action) this.arrives(r.action);
    if (r.plan) this.arrives(r.plan);
    for (const t of r.tasks ?? []) this.arrives(t);
    for (const f of this.run) {
      if (Date.now() - f.since < NEW) continue; // started after that summary was built
      if (isBlock(f.thing)) this.#question(f); else if (busy(f.thing)) { if (r.action?.id !== f.id && r.plan?.id !== f.id) this.#question(f); } else if (r.tasks && !r.tasks.some((t) => t.id === f.id)) this.#later(1000, () => this.#loss(f.id)); // its end may arrive right behind
    }
  }

  /** When this one ends, on this screen (a cable's long result). */
  onEnd(id: string, f: (x: Action) => void) {
    const x = this.#finish(id);
    if (x && isAction(x)) f(x); else this.#onEnd.set(id, f); // its end may have arrived before the response
  }

  /** The strip already shows that failure: it is not repeated in a notice. */
  alreadySaid = (detail: string) => this.#faults.includes(detail);

  remove(id: string) { this.rows = this.rows.filter((f) => f.id !== id); }

  clean() {
    clearInterval(this.#clock);
    this.#clock = undefined;
    for (const t of this.#deadlines) clearTimeout(t);
    this.#deadlines.clear();
    this.#onEnd.clear();
    this.#faults = [];
    this.rows = [];
    this.#sent = [];
  }

  #changes(id: string, f: (x: Row) => Row) { this.rows = this.rows.map((x) => (x.id === id ? f(x) : x)); }
  #put(f: Row) {
    const spare = this.rows.length + 1 - ROWS, old = this.rows.filter((x) => x.thing.phase !== 'in_progress').slice(0, Math.max(0, spare));
    this.rows = [...this.rows.filter((x) => !old.includes(x)), f];
  }

  #ends(x: Thing) {
    this.#finishedList = [...this.#finishedList.slice(-49), x];
    const f = this.rows.find((y) => y.id === x.id), end = x.end ? Date.parse(x.end) : this.#now();
    if (isAction(x)) { this.#onEnd.get(x.id)?.(x); this.#onEnd.delete(x.id); }
    if (!f && this.#now() - end > OLD) return; // arrived on resume: no longer news
    if (x.phase === 'failed') this.#faults = [...this.#faults.slice(-4), x.detail];
    const timeout = Math.max(1, Math.round((end - Date.parse(x.start)) / 1000));
    const already = () => {
      if (f && this.#finish(x.id) !== x) return; // it was run again meanwhile
      if (f) this.#changes(x.id, (y) => ({ ...y, thing: x, timeout, loss: false })); else this.#put({ id: x.id, thing: x, since: Date.now(), carries: 0, timeout });
      if (x.phase === 'done' || this.wall) this.#later(x.phase === 'done' ? REMAINS : WALL, () => this.remove(x.id));
    };
    // One that takes a second can still be read.
    const missing = f ? READS - (Date.now() - f.since) : 0;
    if (missing > 0) this.#later(missing, already); else already();
  }

  #loss(id: string) {
    const f = this.run.find((x) => x.id === id);
    if (!f || this.#finish(id)) return;
    this.#changes(id, (y) => ({ ...y, loss: true, timeout: Math.max(1, this.#carries(y.thing)), thing: { ...y.thing, phase: 'failed', detail: tr('common.isntKnownHowEnded') } as Thing }));
    if (this.wall) this.#later(WALL, () => { if (this.rows.some((x) => x.id === id && x.loss)) this.remove(id); });
  }

  #tic() {
    if (!this.run.length) { clearInterval(this.#clock); this.#clock = undefined; return; }
    for (const f of this.run) {
      if (this.#finish(f.id)) continue; // how it ended is known: it only needs showing
      const carries = this.#carries(f.thing);
      this.#changes(f.id, (x) => ({ ...x, carries }));
      if (carries > limit(f.thing)) this.#loss(f.id);
      else if ((busy(f.thing) || isBlock(f.thing)) && carries % 4 === 0) this.#question(f); // in case the end event was lost
    }
  }

  #question({ id, thing }: Row) {
    const what: Promise<Thing> = isPlan(thing) ? request(api.GET('/network/plans/{plan}', { params: { path: { plan: id } } })) : isBlock(thing) ? request(api.GET('/network/wifi/blocks/changes/{change}', { params: { path: { change: id } } })) : request(api.GET('/actions/{action}', { params: { path: { action: id } } }));
    void what.then((x) => this.arrives(x)).catch((f: { state?: number }) => { if (f.state === 404) this.#loss(id); });
  }
}

export const progress = new Progress();
