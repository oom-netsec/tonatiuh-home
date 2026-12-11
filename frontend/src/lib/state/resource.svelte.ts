// Cached API reads: on returning to a view the latest is painted and refreshed behind. No polling: events refresh it.
import { Failure } from '#lib/api/client';

export class Resource<T> {
  data = $state.raw<T | null>(null);
  error = $state.raw<Failure | null>(null);
  loading = $state(false);
  uses = 0;
  #turn = 0;

  constructor(public group: string, private read: () => Promise<T>) {}

  load = async () => {
    const mine = ++this.#turn;
    this.loading = true;
    try {
      const d = await this.read();
      if (mine !== this.#turn) return; // a newer read is already there
      if (this.data === null || JSON.stringify(d) !== JSON.stringify(this.data)) this.data = d; // the same data is not repainted
      this.error = null;
    } catch (f) {
      if (mine !== this.#turn) return;
      this.error = f instanceof Failure ? f : new Failure('internal', String(f), 0);
    } finally {
      if (mine === this.#turn) this.loading = false;
    }
  };
}

const cache = new Map<string, Resource<unknown>>();
let pending: ReturnType<typeof setTimeout> | undefined;
let groups = new Set<string>();
let all = false;

/** Requests again what is on screen from that group; what isn't is forgotten. `null` = all. Bursts are merged. */
export function refresh(group: string | null) {
  if (group === null) all = true;
  else groups.add(group);
  pending ??= setTimeout(() => { // not postponed: a burst with no pause would leave the view stale
    pending = undefined;
    const [g, t] = [groups, all];
    groups = new Set();
    all = false;
    for (const [k, r] of cache) if (t || g.has(r.group)) { if (r.uses) void r.load(); else cache.delete(k); }
  }, 250);
}

export const forget = () => cache.clear();

/** Called when a component is created. `key` identifies the read; `group` says which event refreshes it. */
export function use<T>(key: string, read: () => Promise<T>, group = ''): Resource<T> {
  let r = cache.get(key) as Resource<T> | undefined;
  if (!r) cache.set(key, (r = new Resource(group, read)) as Resource<unknown>);
  const east = r;
  $effect(() => {
    east.uses++;
    void east.load();
    return () => { east.uses--; };
  });
  return east;
}
