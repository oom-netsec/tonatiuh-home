import { hallar, LARGO, VACIO, type Opciones, type Resultado } from './buscar';
import type { Fila } from './comparar';

const PLAZO = 600, PAUSA = 150; // ms

/** Se busca en un hilo aparte, para no trabar la página con miles de líneas, y se corta si una expresión tarda. Mientras se teclea, se espera. */
export class Buscador {
  resultado = $state.raw<Resultado>(VACIO);
  buscando = $state(false);
  #w: Worker | null = null;
  #n = 0;
  #plazo: ReturnType<typeof setTimeout> | undefined;
  #pausa: ReturnType<typeof setTimeout> | undefined;
  #mandadas = false;

  constructor(private filas: Fila[], private plazo = PLAZO) {}

  buscar(q: string, o: Opciones) {
    const n = ++this.#n;
    clearTimeout(this.#plazo);
    clearTimeout(this.#pausa);
    if (this.#corriendo) this.#cortar(); // la anterior seguía: no se espera
    if (!q || q.length > LARGO) return this.#pon(hallar(this.filas, q, o));
    this.buscando = true;
    this.#pausa = setTimeout(() => this.#mandar(n, q, o), PAUSA);
  }

  #corriendo = false;
  #mandar(n: number, q: string, o: Opciones) {
    const sin = () => this.#pon(o.regex ? { ...VACIO, error: 'mala' } : hallar(this.filas, q, o)); // sin hilo: el texto aquí; una expresión, no
    try { this.#w ??= new Worker(new URL('./buscar.worker.ts', import.meta.url), { type: 'module' }); } catch { return sin(); }
    const primera = !this.#mandadas;
    this.#w.onmessage = (ev: MessageEvent<{ n: number; r: Resultado }>) => { if (ev.data.n === this.#n) { clearTimeout(this.#plazo); this.#pon(ev.data.r); } };
    this.#w.onerror = () => { if (n === this.#n) { this.#cortar(); sin(); } };
    this.#w.postMessage({ ...(primera ? { filas: this.filas } : {}), n, q, o });
    this.#mandadas = this.#corriendo = true;
    this.#plazo = setTimeout(() => { if (n === this.#n) { this.#cortar(); this.#pon({ ...VACIO, error: 'tarda' }); } }, primera ? this.plazo * 4 : this.plazo); // la primera también arranca el hilo
  }

  #pon(r: Resultado) { this.buscando = this.#corriendo = false; this.resultado = r; }
  #cortar() { this.#w?.terminate(); this.#w = null; this.#mandadas = this.#corriendo = false; }
  soltar() { this.#n++; clearTimeout(this.#plazo); clearTimeout(this.#pausa); this.#cortar(); }
}
