// Los textos del servidor en el idioma activo (contrato 1.5): su español se queda si es español, o si falta la clave o un dato.
// Se traducen al llegar, en un solo lugar (respuestas, eventos y errores): las vistas leen los mismos campos de siempre.
import { ACCION } from '#lib/estado/curso.svelte';
import { nombreCampo } from '#lib/cambios';
import { fecha, num, porIdioma } from '#lib/formato';
import { aislar, idioma } from './idioma.svelte';

type Tipo = 'cadena' | 'mac' | 'ip' | 'puerto' | 'entero' | 'segundos' | 'momento' | 'accion' | 'campo' | 'cadenas' | 'puertos' | 'pares' | 'texto';
type Forma = string | { one: string; other: string };
export interface Servidor { textos: Record<string, readonly [Forma, Record<string, string>?]>; asiento: Record<string, string>; pares: Record<string, string> }
interface Texto { clave: string; datos: Record<string, unknown> }

const cat: Servidor = { textos: {}, asiento: {}, pares: {} };
const bajado = { base: false, errores: false };
const suma = (c: Partial<Servidor>) => { Object.assign(cat.textos, c.textos); Object.assign(cat.asiento, c.asiento); Object.assign(cat.pares, c.pares); };
/** Antes de traducir algo; los errores, solo cuando hay uno. Sin red se queda el español: nunca se cae una vista por esto. */
export async function listo(error = false): Promise<void> {
  if (idioma.actual === 'es') return;
  try {
    if (!bajado.base) { suma((await import('#gen/servidor-en')).default); bajado.base = true; }
    if (error && !bajado.errores) { suma((await import('#gen/errores-en')).default); bajado.errores = true; }
  } catch { /* otra vez será */ }
}

const esObjeto = (x: unknown): x is Record<string, unknown> => !!x && typeof x === 'object' && !Array.isArray(x);
const cadena = (x: unknown) => (typeof x === 'string' ? aislar(x) : undefined);
const de = <T>(o: Record<string, T>, k: string): T | undefined => (Object.hasOwn(o, k) ? o[k] : undefined); // «constructor» no es una clave
const FALLA = ['abierto', 'en corto', 'impedancia mala', 'roto', 'indeterminado']; // en ellas la distancia es dónde; en las demás, el largo
const PALABRAS_ES: Record<string, string> = { par: 'par', largo: 'largo', falla: 'falla a' };
/** Un par de la prueba de cable: «largo 12 m» o «falla a 12 m» según `distanciaEs` (1.21); sin él, según el estado. */
export function textoPar(p: unknown): string | undefined {
  if (!esObjeto(p) || typeof p.estado !== 'string') return undefined;
  const es = idioma.actual === 'es', w = es ? PALABRAS_ES : cat.pares, estado = es ? p.estado : (de(cat.pares, p.estado) ?? p.estado);
  const d = typeof p.distancia === 'number' ? `${num(p.distancia)} ${cadena(p.unidad) ?? ''}`.trim() : '';
  const como = p.distanciaEs === 'largo' || p.distanciaEs === 'falla' ? p.distanciaEs : FALLA.includes(p.estado) ? 'falla' : 'largo';
  return `${w.par ?? ''} ${String(p.pines ?? '')} ${estado}${d ? `, ${w[como] ?? ''} ${d}` : ''}`;
}
const unir = porIdioma((r) => new Intl.ListFormat(r, { type: 'conjunction' }));
const tiempo = (s: number) => (s < 60 ? `${num(s)} s` : s < 3600 ? `${num(Math.round(s / 60))} min` : `${num(Math.round(s / 3600))} h`);
const lista = (x: unknown, f: (y: unknown) => string | undefined) => { if (!Array.isArray(x)) return undefined; const r = x.map(f); return r.every((y) => y !== undefined) ? r : undefined; };

/** Un dato según su tipo; sin valor si falta o no es lo que se esperaba. */
const DE: Record<Tipo, (x: unknown) => string | undefined> = {
  cadena, mac: cadena, ip: cadena, puerto: cadena,
  entero: (x) => (typeof x === 'number' ? num(x) : undefined),
  segundos: (x) => (typeof x === 'number' ? tiempo(x) : undefined),
  momento: (x) => (typeof x === 'string' && !Number.isNaN(Date.parse(x)) ? fecha(x) : undefined),
  accion: (x) => (typeof x === 'string' ? (de(ACCION as Record<string, string>, x) ?? x) : undefined),
  campo: (x) => (typeof x === 'string' ? nombreCampo(x) : undefined),
  cadenas: (x) => { const l = lista(x, cadena); return l && unir().format(l as string[]); },
  puertos: (x) => { const l = lista(x, (p) => (esObjeto(p) && typeof p.puerto === 'string' ? (cadena(p.descripcion) ? `${cadena(p.descripcion)} (${p.puerto})` : p.puerto) : undefined)); return l && unir().format(l as string[]); },
  pares: (x) => lista(x, textoPar)?.join(' · '),
  texto: (x) => (esObjeto(x) && typeof x.clave === 'string' ? decir({ clave: x.clave, datos: esObjeto(x.datos) ? x.datos : {} }) : undefined),
};

export function decir({ clave, datos }: Texto): string | undefined {
  const m = de(cat.textos, clave);
  if (!m) return undefined;
  const [forma, tipos = {}] = m, texto = typeof forma === 'string' ? forma : idioma.plural.select(Number(datos.n)) === 'one' ? forma.one : forma.other;
  if (typeof forma !== 'string' && typeof datos.n !== 'number') return undefined;
  let falta = false;
  const r = texto.replace(/\{(\w+)\}/g, (_, k: string) => { const v = de(DE as Record<string, (x: unknown) => string | undefined>, de(tipos, k) ?? '')?.(de(datos, k)); if (v === undefined) falta = true; return v ?? ''; });
  return falta ? undefined : r;
}

const textoDe = (x: unknown): string | undefined => (esObjeto(x) && typeof x.clave === 'string' ? decir({ clave: x.clave, datos: esObjeto(x.datos) ? x.datos : {} }) : undefined);
function campos(o: Record<string, unknown>, textos: Record<string, unknown>) {
  const r = { ...o }, partes = new Map<string, Map<number, string | undefined>>();
  for (const [k, t] of Object.entries(textos)) {
    const m = /^(\w+)\.(\d+)$/.exec(k);
    if (m) partes.set(m[1]!, (partes.get(m[1]!) ?? new Map()).set(Number(m[2]), textoDe(t)));
    else if (typeof o[k] === 'string') r[k] = textoDe(t) ?? o[k];
  }
  for (const [k, p] of partes) {
    const v = o[k];
    if (Array.isArray(v)) r[k] = v.map((x: unknown, i) => p.get(i) ?? x);
    else if (typeof v === 'string') { const l = [...p].sort((a, b) => a[0] - b[0]).map((x) => x[1]); if (l.every((x) => x !== undefined)) r[k] = l.join(' '); } // varios seguidos: o todos, o el español
  }
  return r;
}
function pasa(x: unknown): unknown {
  if (Array.isArray(x)) return x.map(pasa);
  if (!esObjeto(x)) return x;
  const r: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(x)) r[k] = k === 'textos' ? v : pasa(v);
  return esObjeto(x.textos) ? campos(r, x.textos) : r;
}
/** Lo que llegó del servidor, con sus textos en el idioma activo. */
export const traducir = <T>(x: T): T => (idioma.actual === 'es' ? x : (pasa(x) as T));
/** Qué se hizo, en la bitácora: se traduce por su valor; lo que no esté se enseña tal cual. */
export const asiento = (que: string) => (idioma.actual === 'es' ? que : (de(cat.asiento, que) ?? que));
