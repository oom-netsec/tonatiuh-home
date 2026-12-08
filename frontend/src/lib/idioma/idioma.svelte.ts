// El idioma activo y sus textos (ADR 0011). Cada idioma se baja en dos partes: la base, antes de pintar, y el resto, al entrar a otra sección.
import type { Datos, Mensaje, Seccion } from './tipos';
import type base from './es/base';
import type resto from './es/resto';

export type Idioma = 'es' | 'en';
type Catalogo = typeof base & typeof resto;
export type Clave = { [S in keyof Catalogo & string]: `${S}.${keyof Catalogo[S] & string}` }[keyof Catalogo & string];
type MensajeDe<K extends Clave> = K extends `${infer S extends keyof Catalogo & string}.${infer M}` ? (M extends keyof Catalogo[S] ? Catalogo[S][M] : never) : never;

const PARTES = {
  es: { base: () => import('./es/base'), resto: () => import('./es/resto') },
  en: { base: () => import('./en/base'), resto: () => import('./en/resto') },
};
export const REGION = { es: 'es-MX', en: 'en-US' } as const;
const CLAVE = 'tonatiuh.idioma';
/** English is the canonical language (0.3): a saved choice wins; without one, Spanish only if the browser asks for it. */
export const idiomaInicial = (g: string | null, navegador: string | undefined): Idioma => (g === 'es' || g === 'en' ? g : /^es\b/i.test(navegador ?? '') ? 'es' : 'en');
const guardado = (): Idioma => { let g: string | null = null; try { g = localStorage.getItem(CLAVE); } catch { /* no storage */ } return idiomaInicial(g, typeof navigator !== 'undefined' ? navigator.language : undefined); };

export class Idiomas {
  actual = $state<Idioma>(guardado());
  constructor(private partes: Record<Idioma, Record<'base' | 'resto', () => Promise<{ default: object }>>> = PARTES) {}

  #textos = $state.raw<Record<string, Seccion>>({});
  #partes = new Set<'base' | 'resto'>();
  plural = $derived(new Intl.PluralRules(this.actual));
  entero = $derived(new Intl.NumberFormat(REGION[this.actual], { maximumFractionDigits: 0 }));

  async #bajar(i: Idioma, partes: Iterable<'base' | 'resto'>) { return Object.assign({}, ...(await Promise.all([...partes].map(async (p) => (await this.partes[i][p]()).default)))) as Record<string, Seccion>; }

  /** Se espera antes de pintar lo que la usa (los `load` de cada sección). */
  async traer(parte: 'base' | 'resto'): Promise<void> {
    if (this.#partes.has(parte)) return;
    const i = this.actual, mas = await this.#bajar(i, [parte]);
    if (i !== this.actual) return this.traer(parte); // cambió mientras bajaba
    this.#partes.add(parte);
    this.#textos = { ...this.#textos, ...mas };
  }

  #turno = 0;
  /** Otro idioma: se baja lo que ya se tenía y se cambia todo de una vez. Manda lo último que se pidió; dice si fue esta. */
  async cambiar(i: Idioma): Promise<boolean> {
    const mio = ++this.#turno;
    if (i !== this.actual) {
      let textos: Record<string, Seccion>, partes: number;
      do { // si otra parte acabó de llegar mientras tanto, también hace falta en el nuevo
        partes = this.#partes.size;
        textos = await this.#bajar(i, this.#partes);
        if (mio !== this.#turno) return false;
      } while (partes !== this.#partes.size);
      this.#textos = textos;
      this.actual = i;
    }
    try { localStorage.setItem(CLAVE, i); } catch { /* vale por esta carga */ }
    return true;
  }

  /** Para pruebas: sin bajar nada. */
  poner(i: Idioma, textos: Record<string, Seccion>) { this.#textos = textos; this.actual = i; this.#partes = new Set(['base', 'resto']); }

  mensaje(k: string): Mensaje | undefined { const p = k.indexOf('.'); return this.#textos[k.slice(0, p)]?.[k.slice(p + 1)]; }
}
export const idioma = new Idiomas();

/** Lo que escribió alguien de derecha a izquierda (o con marcas de dirección) no voltea la frase que lo rodea. */
export const aislar = (s: string) => (/[\u0590-\u08ff\ufb1d-\ufefc\u202a-\u202e\u2066-\u2069]/.test(s) ? `\u2068${s.replace(/[\u202a-\u202e\u2066-\u2069]/g, '')}\u2069` : s);

/** El texto de una clave en el idioma activo. Los datos llegan con su formato; solo `n` de un plural se escribe como número del idioma. */
export function di<K extends Clave>(k: K, ...[d]: Datos<MensajeDe<K>>): string {
  const m = idioma.mensaje(k), datos = (d ?? {}) as Record<string, string | number | null | undefined>;
  if (m === undefined) return k;
  const texto = typeof m === 'string' ? m : idioma.plural.select(Number(datos.n)) === 'one' ? m.one : m.other;
  return texto.replace(/\{(\w+)\}/g, (_, p: string) => (p === 'n' && typeof m !== 'string' && typeof datos.n === 'number' ? idioma.entero.format(datos.n) : aislar(String(datos[p] ?? ''))));
}
