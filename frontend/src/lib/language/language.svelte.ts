// El idioma activo y sus textos (ADR 0011). Cada idioma se baja en dos partes: la base, antes de pintar, y el resto, al entrar a otra sección.
import '#lib/storage-moves'; // before reading the saved language
import type { Data, Message, Section } from './types';
import type base from './es/base';
import type rest from './es/rest';

export type Language = 'es' | 'en';
type Catalog = typeof base & typeof rest;
export type Key = { [S in keyof Catalog & string]: `${S}.${keyof Catalog[S] & string}` }[keyof Catalog & string];
type MessageOf<K extends Key> = K extends `${infer S extends keyof Catalog & string}.${infer M}` ? (M extends keyof Catalog[S] ? Catalog[S][M] : never) : never;

const PARTS = {
  es: { base: () => import('./es/base'), rest: () => import('./es/rest') },
  en: { base: () => import('./en/base'), rest: () => import('./en/rest') },
};
export const REGION = { es: 'es-MX', en: 'en-US' } as const;
const KEY = 'tonatiuh.language';
/** English is the canonical language (0.3): a saved choice wins; without one, Spanish only if the browser asks for it. */
export const initialLanguage = (g: string | null, browser: string | undefined): Language => (g === 'es' || g === 'en' ? g : /^es\b/i.test(browser ?? '') ? 'es' : 'en');
const saved = (): Language => { let g: string | null = null; try { g = localStorage.getItem(KEY); } catch { /* no storage */ } return initialLanguage(g, typeof navigator !== 'undefined' ? navigator.language : undefined); };

export class Languages {
  current = $state<Language>(saved());
  constructor(private parts: Record<Language, Record<'base' | 'rest', () => Promise<{ default: object }>>> = PARTS) {}

  #texts = $state.raw<Record<string, Section>>({});
  #parts = new Set<'base' | 'rest'>();
  plural = $derived(new Intl.PluralRules(this.current));
  integer = $derived(new Intl.NumberFormat(REGION[this.current], { maximumFractionDigits: 0 }));

  async #download(i: Language, parts: Iterable<'base' | 'rest'>) { return Object.assign({}, ...(await Promise.all([...parts].map(async (p) => (await this.parts[i][p]()).default)))) as Record<string, Section>; }

  /** Se espera antes de pintar lo que la usa (los `load` de cada sección). */
  async fetch(part: 'base' | 'rest'): Promise<void> {
    if (this.#parts.has(part)) return;
    const i = this.current, more = await this.#download(i, [part]);
    if (i !== this.current) return this.fetch(part); // cambió mientras bajaba
    this.#parts.add(part);
    this.#texts = { ...this.#texts, ...more };
  }

  #turn = 0;
  /** Otro idioma: se baja lo que ya se tenía y se cambia todo de una vez. Manda lo último que se pidió; dice si fue esta. */
  async change(i: Language): Promise<boolean> {
    const mine = ++this.#turn;
    if (i !== this.current) {
      let texts: Record<string, Section>, parts: number;
      do { // si otra parte acabó de llegar mientras tanto, también hace falta en el nuevo
        parts = this.#parts.size;
        texts = await this.#download(i, this.#parts);
        if (mine !== this.#turn) return false;
      } while (parts !== this.#parts.size);
      this.#texts = texts;
      this.current = i;
    }
    try { localStorage.setItem(KEY, i); } catch { /* vale por esta carga */ }
    return true;
  }

  /** Para pruebas: sin bajar nada. */
  set(i: Language, texts: Record<string, Section>) { this.#texts = texts; this.current = i; this.#parts = new Set(['base', 'rest']); }

  message(k: string): Message | undefined { const p = k.indexOf('.'); return this.#texts[k.slice(0, p)]?.[k.slice(p + 1)]; }
}
export const language = new Languages();

/** Lo que escribió alguien de derecha a izquierda (o con marcas de dirección) no voltea la frase que lo rodea. */
export const isolate = (s: string) => (/[\u0590-\u08ff\ufb1d-\ufefc\u202a-\u202e\u2066-\u2069]/.test(s) ? `\u2068${s.replace(/[\u202a-\u202e\u2066-\u2069]/g, '')}\u2069` : s);

/** El texto de una clave en el idioma activo. Los datos llegan con su formato; solo `n` de un plural se escribe como número del idioma. */
export function tr<K extends Key>(k: K, ...[d]: Data<MessageOf<K>>): string {
  const m = language.message(k), data = (d ?? {}) as Record<string, string | number | null | undefined>;
  if (m === undefined) return k;
  const text = typeof m === 'string' ? m : language.plural.select(Number(data.n)) === 'one' ? m.one : m.other;
  return text.replace(/\{(\w+)\}/g, (_, p: string) => (p === 'n' && typeof m !== 'string' && typeof data.n === 'number' ? language.integer.format(data.n) : isolate(String(data[p] ?? ''))));
}
