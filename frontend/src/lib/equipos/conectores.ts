// «Agregar aparato» (contrato 0.2): revisar los campos de un conector y armar el bloque que se manda. Sin textos: las vistas dicen qué falla.
import type { E } from '#lib/api/cliente';

export type Valor = string | boolean;
export type Falla = 'falta' | 'ip' | 'puerto' | 'url' | 'huella' | 'mac' | 'direccion' | 'json';

const IP = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
const ESTRUCTURA = new Set(['lista', 'mapa', 'campos']);
const json = (s: string): unknown => { try { return JSON.parse(s); } catch { return undefined; } };
const objeto = (x: unknown) => !!x && typeof x === 'object' && !Array.isArray(x);

/** Qué tiene mal un valor según su tipo; null si está bien. Lo opcional vacío está bien. */
export function falla(tipo: E['CampoConector']['tipo'], v: Valor, opcional: boolean): Falla | null {
  if (tipo === 'si') return null;
  const s = String(v).trim();
  if (!s) return opcional ? null : 'falta';
  switch (tipo) {
    case 'ip': return IP.test(s) ? null : 'ip';
    case 'puerto': return /^\d+$/.test(s) ? (+s >= 1 && +s <= 65535 ? null : 'puerto') : /^[A-Za-z]+[\d/.]+$/.test(s) ? null : 'puerto';
    case 'url': { let u: URL; try { u = new URL(s); } catch { return 'url'; } return /^https?:$/.test(u.protocol) && !u.username && !u.password ? null : 'url'; }
    case 'huella': return /^[0-9a-f]{64}$/i.test(s.replaceAll(':', '')) ? null : 'huella';
    case 'mac': return /^[0-9a-f]{2}([:-][0-9a-f]{2}){5}$/i.test(s) ? null : 'mac';
    case 'direccion': return /^[A-Za-z0-9.-]+:\d{1,5}$/.test(s) ? null : 'direccion';
    case 'lista': return Array.isArray(json(s)) ? null : 'json';
    case 'mapa': case 'campos': return objeto(json(s)) ? null : 'json';
    default: return null;
  }
}

/** El bloque para probar o guardar. Un secreto viaja solo si se escribió (texto) o se quitó (null); el que no se toca se queda. */
export function armarBloque(t: Pick<E['TipoConector'], 'campos' | 'secretos'>, valores: Record<string, Valor | undefined>, secretos: Record<string, string | null | undefined>): E['BloqueNuevo'] {
  const campos: Record<string, unknown> = {};
  for (const c of t.campos) {
    const v = valores[c.nombre];
    if (c.tipo === 'si') { if (v !== undefined) campos[c.nombre] = !!v; continue; }
    const s = String(v ?? '').trim();
    if (!s) continue;
    campos[c.nombre] = ESTRUCTURA.has(c.tipo) ? json(s) : c.tipo === 'puerto' && /^\d+$/.test(s) ? +s : s;
  }
  const s: Record<string, string | null> = {};
  for (const x of t.secretos) { const v = secretos[x.nombre]; if (v === null || (typeof v === 'string' && v !== '')) s[x.nombre] = v; }
  return { campos, secretos: s };
}

/** Lo guardado, de vuelta en los campos para editarlo. Los secretos nunca vienen. */
export function valoresDe(t: Pick<E['TipoConector'], 'campos'>, guardado: Record<string, unknown> | undefined): Record<string, Valor> {
  return Object.fromEntries(t.campos.map((c) => {
    const v = guardado?.[c.nombre];
    if (c.tipo === 'si') return [c.nombre, !!v];
    return [c.nombre, v == null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v)];
  }));
}

const DESTINO = new Set(['ip', 'url', 'direccion', 'lista']);
/** Como el núcleo (auditoría 0.2): si cambió adónde se conecta, los secretos guardados no se usan; hay que escribirlos de nuevo. */
export function otroDestino(t: Pick<E['TipoConector'], 'campos'>, valores: Record<string, Valor | undefined>, guardado: Record<string, unknown> | undefined): boolean {
  if (!guardado) return false;
  const ahora = armarBloque({ campos: t.campos, secretos: [] }, valores, {}).campos;
  return t.campos.some((c) => DESTINO.has(c.tipo) && JSON.stringify(ahora[c.nombre] ?? null) !== JSON.stringify(guardado[c.nombre] ?? null));
}
