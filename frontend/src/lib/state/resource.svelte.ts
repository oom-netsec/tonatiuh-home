// Lecturas de la API con caché: al volver a una vista se pinta lo último y se refresca atrás. Sin sondeo: se refresca por eventos.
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
      if (mine !== this.#turn) return; // ya hay una lectura más nueva
      if (this.data === null || JSON.stringify(d) !== JSON.stringify(this.data)) this.data = d; // lo mismo no se vuelve a pintar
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

/** Vuelve a pedir lo que se está viendo de ese grupo; lo que no se ve se olvida. `null` = todo. Junta las ráfagas. */
export function refresh(group: string | null) {
  if (group === null) all = true;
  else groups.add(group);
  pending ??= setTimeout(() => { // no se pospone: una ráfaga sin pausa dejaría la vista vieja
    pending = undefined;
    const [g, t] = [groups, all];
    groups = new Set();
    all = false;
    for (const [k, r] of cache) if (t || g.has(r.group)) { if (r.uses) void r.load(); else cache.delete(k); }
  }, 250);
}

export const forget = () => cache.clear();

/** Se llama al crear un componente. `clave` identifica la lectura; `grupo` dice qué evento la refresca. */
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
