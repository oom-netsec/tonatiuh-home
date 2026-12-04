import { di } from '#lib/idioma/idioma.svelte';
import { Falla } from '#lib/api/cliente';

/** Lista por cursor: «cargar más» agrega; nunca pide todo. */
export class Paginas<T> {
  datos = $state.raw<T[]>([]);
  siguiente = $state<string | null>(null);
  cargando = $state(false);
  listo = $state(false);
  error = $state('');
  #turno = 0;
  constructor(private leer: (cursor: string | undefined) => Promise<{ datos: T[]; siguiente: string | null }>) {}
  #pide = async (cursor: string | undefined) => {
    const mio = ++this.#turno;
    this.cargando = true;
    try {
      const r = await this.leer(cursor);
      if (mio !== this.#turno) return;
      this.datos = cursor ? [...this.datos, ...r.datos] : r.datos;
      this.siguiente = r.siguiente;
      this.error = '';
      this.listo = true;
    } catch (f) { if (mio === this.#turno) this.error = f instanceof Falla ? f.message : di('comun.algoFallo2'); } finally { if (mio === this.#turno) this.cargando = false; }
  };
  empezar = () => this.#pide(undefined);
  mas = () => (this.siguiente ? this.#pide(this.siguiente) : Promise.resolve());
}
