// Server texts in the active language: its Spanish stays if the language is Spanish, or if the key or a value is missing.
// Translated on arrival, in one place (responses, events and errors): views read the same fields as always.
import { ACTION } from '#lib/state/progress.svelte';
import { fieldName } from '#lib/changes';
import { date, num, byLanguage } from '#lib/format';
import { isolate, language } from './language.svelte';

type Type = 'string' | 'mac' | 'ip' | 'port' | 'integer' | 'seconds' | 'moment' | 'action' | 'field' | 'strings' | 'ports' | 'pairs' | 'text';
type Shape = string | { one: string; other: string };
export interface Server { texts: Record<string, readonly [Shape, Record<string, string>?]>; auditEntry: Record<string, string>; pairs: Record<string, string> }
interface Text { key: string; data: Record<string, unknown> }

const cat: Server = { texts: {}, auditEntry: {}, pairs: {} };
const downloaded = { base: false, errors: false, language: '' };
const CATALOG = { en: { base: () => import('#gen/server-en'), errors: () => import('#gen/errors-en') }, es: { base: () => import('#gen/server-es'), errors: () => import('#gen/errors-es') } };
const sum = (c: Partial<Server>) => { Object.assign(cat.texts, c.texts); Object.assign(cat.auditEntry, c.auditEntry); Object.assign(cat.pairs, c.pairs); };
/** Before translating anything; the errors, only when there is one. With no network the Spanish stays: a view never breaks over this. */
export async function ready(error = false): Promise<void> {
  const l = language.current; // the core speaks English; each language says its texts again from its own catalog, with its own numbers and dates
  if (downloaded.language !== l) { cat.texts = {}; cat.auditEntry = {}; cat.pairs = {}; Object.assign(downloaded, { base: false, errors: false, language: l }); }
  try {
    if (!downloaded.base) { sum((await CATALOG[l].base()).default); downloaded.base = true; }
    if (error && !downloaded.errors) { sum((await CATALOG[l].errors()).default); downloaded.errors = true; }
  } catch { /* next time */ }
}

/** A good answer can carry an error text (a Wi-Fi block's «not configured»): then the error catalog is needed too. English needs none. */
export const carriesErrorText = (x: unknown) => language.current !== 'en' && JSON.stringify(x ?? null).includes('"key":"error.');

const isObject = (x: unknown): x is Record<string, unknown> => !!x && typeof x === 'object' && !Array.isArray(x);
const string = (x: unknown) => (typeof x === 'string' ? isolate(x) : undefined);
const de = <T>(or: Record<string, T>, k: string): T | undefined => (Object.hasOwn(or, k) ? or[k] : undefined); // «constructor» is not a key
const FAILURE = ['open', 'shorted', 'impedance_mismatch', 'broken', 'undetermined']; // for these the distance is where; for the rest, the length
const ES_WORDS: Record<string, string> = { pair: 'par', length: 'largo', failure: 'falla a', unknown: 'desconocido', ok: 'bien', unterminated: 'sin terminar', unmeasurable: 'no se puede medir', open: 'abierto', shorted: 'en corto', impedance_mismatch: 'impedancia mala', broken: 'roto', undetermined: 'indeterminado' };
/** A cable test pair: «length 12 m» or «failure at 12 m» by `isDistance`; without it, by the state. */
export function pairText(p: unknown): string | undefined {
  if (!isObject(p) || typeof p.state !== 'string') return undefined;
  const es = language.current === 'es', w = es ? ES_WORDS : cat.pairs, state = de(w, p.state) ?? p.state;
  const d = typeof p.distance === 'number' ? `${num(p.distance)} ${string(p.unit) ?? ''}`.trim() : '';
  const how = p.isDistance === 'length' || p.isDistance === 'failure' ? p.isDistance : FAILURE.includes(p.state) ? 'failure' : 'length';
  return `${w.pair ?? ''} ${String(p.pins ?? '')} ${state}${d ? `, ${w[how] ?? ''} ${d}` : ''}`;
}
const join = byLanguage((r) => new Intl.ListFormat(r, { type: 'conjunction' }));
const time = (s: number) => (s < 60 ? `${num(s)} s` : s < 3600 ? `${num(Math.round(s / 60))} min` : `${num(Math.round(s / 3600))} h`);
const list = (x: unknown, f: (y: unknown) => string | undefined) => { if (!Array.isArray(x)) return undefined; const r = x.map(f); return r.every((y) => y !== undefined) ? r : undefined; };

/** A value by its type; no value if missing or not what was expected. */
const DE: Record<Type, (x: unknown) => string | undefined> = {
  string, mac: string, ip: string, port: string,
  integer: (x) => (typeof x === 'number' ? num(x) : undefined),
  seconds: (x) => (typeof x === 'number' ? time(x) : undefined),
  moment: (x) => (typeof x === 'string' && !Number.isNaN(Date.parse(x)) ? date(x) : undefined),
  action: (x) => (typeof x === 'string' ? (de(ACTION as Record<string, string>, x) ?? x) : undefined),
  field: (x) => (typeof x === 'string' ? fieldName(x) : undefined),
  strings: (x) => { const l = list(x, string); return l && join().format(l as string[]); },
  ports: (x) => { const l = list(x, (p) => (isObject(p) && typeof p.port === 'string' ? (string(p.description) ? `${string(p.description)} (${p.port})` : p.port) : undefined)); return l && join().format(l as string[]); },
  pairs: (x) => list(x, pairText)?.join(' · '),
  text: (x) => (isObject(x) && typeof x.key === 'string' ? say({ key: x.key, data: isObject(x.data) ? x.data : {} }) : undefined),
};

export function say({ key, data }: Text): string | undefined {
  const m = de(cat.texts, key);
  if (!m) return undefined;
  const [shape, types = {}] = m, text = typeof shape === 'string' ? shape : language.plural.select(Number(data.n)) === 'one' ? shape.one : shape.other;
  if (typeof shape !== 'string' && typeof data.n !== 'number') return undefined;
  let missing = false;
  const r = text.replace(/\{(\w+)\}/g, (_, k: string) => { const v = de(DE as Record<string, (x: unknown) => string | undefined>, de(types, k) ?? '')?.(de(data, k)); if (v === undefined) missing = true; return v ?? ''; });
  return missing ? undefined : r;
}

const textOf = (x: unknown): string | undefined => (isObject(x) && typeof x.key === 'string' ? say({ key: x.key, data: isObject(x.data) ? x.data : {} }) : undefined);
function fields(or: Record<string, unknown>, texts: Record<string, unknown>) {
  const r = { ...or }, parts = new Map<string, Map<number, string | undefined>>();
  for (const [k, t] of Object.entries(texts)) {
    const m = /^(\w+)\.(\d+)$/.exec(k);
    if (m) parts.set(m[1]!, (parts.get(m[1]!) ?? new Map()).set(Number(m[2]), textOf(t)));
    else if (typeof or[k] === 'string') r[k] = textOf(t) ?? or[k];
  }
  for (const [k, p] of parts) {
    const v = or[k];
    if (Array.isArray(v)) r[k] = v.map((x: unknown, i) => p.get(i) ?? x);
    else if (typeof v === 'string') { const l = [...p].sort((a, b) => a[0] - b[0]).map((x) => x[1]); if (l.every((x) => x !== undefined)) r[k] = l.join(' '); } // several in a row: all of them, or the Spanish
  }
  return r;
}
function passes(x: unknown): unknown {
  if (Array.isArray(x)) return x.map(passes);
  if (!isObject(x) || Object.getPrototypeOf(x) !== Object.prototype) return x; // a Blob (an image, a file) goes as it came
  const r: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(x)) r[k] = k === 'texts' ? v : passes(v);
  return isObject(x.texts) ? fields(r, x.texts) : r;
}
/** What came from the server, with its texts in the active language. */
export const translate = <T>(x: T): T => passes(x) as T;
/** What was done, in the audit log: translated by its value; anything missing is shown as is. */
export const auditEntry = (what: string) => (language.current === 'es' ? what : (de(cat.auditEntry, what) ?? what));
