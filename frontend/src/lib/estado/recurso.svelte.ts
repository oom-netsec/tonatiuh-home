// Lecturas de la API con caché: al volver a una vista se pinta lo último y se refresca atrás. Sin sondeo: se refresca por eventos.
import { Falla } from '#lib/api/cliente';

export class Recurso<T> {
  datos = $state.raw<T | null>(null);
  error = $state.raw<Falla | null>(null);
  cargando = $state(false);
  usos = 0;
  #turno = 0;

  constructor(public grupo: string, private leer: () => Promise<T>) {}

  cargar = async () => {
    const mio = ++this.#turno;
    this.cargando = true;
    try {
      const d = await this.leer();
      if (mio !== this.#turno) return; // ya hay una lectura más nueva
      if (this.datos === null || JSON.stringify(d) !== JSON.stringify(this.datos)) this.datos = d; // lo mismo no se vuelve a pintar
      this.error = null;
    } catch (f) {
      if (mio !== this.#turno) return;
      this.error = f instanceof Falla ? f : new Falla('interno', String(f), 0);
    } finally {
      if (mio === this.#turno) this.cargando = false;
    }
  };
}

const cache = new Map<string, Recurso<unknown>>();
let pendiente: ReturnType<typeof setTimeout> | undefined;
let grupos = new Set<string>();
let todos = false;

/** Vuelve a pedir lo que se está viendo de ese grupo; lo que no se ve se olvida. `null` = todo. Junta las ráfagas. */
export function refrescar(grupo: string | null) {
  if (grupo === null) todos = true;
  else grupos.add(grupo);
  pendiente ??= setTimeout(() => { // no se pospone: una ráfaga sin pausa dejaría la vista vieja
    pendiente = undefined;
    const [g, t] = [grupos, todos];
    grupos = new Set();
    todos = false;
    for (const [k, r] of cache) if (t || g.has(r.grupo)) { if (r.usos) void r.cargar(); else cache.delete(k); }
  }, 250);
}

export const olvidar = () => cache.clear();

/** Se llama al crear un componente. `clave` identifica la lectura; `grupo` dice qué evento la refresca. */
export function usar<T>(clave: string, leer: () => Promise<T>, grupo = ''): Recurso<T> {
  let r = cache.get(clave) as Recurso<T> | undefined;
  if (!r) cache.set(clave, (r = new Recurso(grupo, leer)) as Recurso<unknown>);
  const este = r;
  $effect(() => {
    este.usos++;
    void este.cargar();
    return () => { este.usos--; };
  });
  return este;
}
