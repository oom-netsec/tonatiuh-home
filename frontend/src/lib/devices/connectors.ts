// «Agregar aparato» (contrato 0.2): revisar los campos de un conector y armar el bloque que se manda. Sin textos: las vistas dicen qué falla.
import type { E } from '#lib/api/client';

export type Value = string | boolean;
export type Failure = 'missing' | 'ip' | 'port' | 'url' | 'fingerprint' | 'mac' | 'address' | 'json';

const IP = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
const STRUCTURE = new Set(['list', 'map', 'fields']);
const json = (s: string): unknown => { try { return JSON.parse(s); } catch { return undefined; } };
const object = (x: unknown) => !!x && typeof x === 'object' && !Array.isArray(x);

/** Qué tiene mal un valor según su tipo; null si está bien. Lo opcional vacío está bien. */
export function failure(type: E['ConnectorField']['type'], v: Value, optional: boolean): Failure | null {
  if (type === 'yes') return null;
  const s = String(v).trim();
  if (!s) return optional ? null : 'missing';
  switch (type) {
    case 'ip': return IP.test(s) ? null : 'ip';
    case 'port': return /^\d+$/.test(s) ? (+s >= 1 && +s <= 65535 ? null : 'port') : /^[A-Za-z]+[\d/.]+$/.test(s) ? null : 'port';
    case 'url': { let u: URL; try { u = new URL(s); } catch { return 'url'; } return /^https?:$/.test(u.protocol) && !u.username && !u.password ? null : 'url'; }
    case 'fingerprint': return /^[0-9a-f]{64}$/i.test(s.replaceAll(':', '')) ? null : 'fingerprint';
    case 'mac': return /^[0-9a-f]{2}([:-][0-9a-f]{2}){5}$/i.test(s) ? null : 'mac';
    case 'address': return /^[A-Za-z0-9.-]+:\d{1,5}$/.test(s) ? null : 'address';
    case 'list': return Array.isArray(json(s)) ? null : 'json';
    case 'map': case 'fields': return object(json(s)) ? null : 'json';
    default: return null;
  }
}

/** El bloque para probar o guardar. Un secreto viaja solo si se escribió (texto) o se quitó (null); el que no se toca se queda. */
export function buildBlock(t: Pick<E['ConnectorType'], 'fields' | 'secrets'>, values: Record<string, Value | undefined>, secrets: Record<string, string | null | undefined>): E['NewConnectorBlock'] {
  const fields: Record<string, unknown> = {};
  for (const c of t.fields) {
    const v = values[c.name];
    if (c.type === 'yes') { if (v !== undefined) fields[c.name] = !!v; continue; }
    const s = String(v ?? '').trim();
    if (!s) continue;
    fields[c.name] = STRUCTURE.has(c.type) ? json(s) : c.type === 'port' && /^\d+$/.test(s) ? +s : s;
  }
  const s: Record<string, string | null> = {};
  for (const x of t.secrets) { const v = secrets[x.name]; if (v === null || (typeof v === 'string' && v !== '')) s[x.name] = v; }
  return { fields, secrets: s };
}

/** Lo guardado, de vuelta en los campos para editarlo. Los secretos nunca vienen. */
export function valuesOf(t: Pick<E['ConnectorType'], 'fields'>, saved: Record<string, unknown> | undefined): Record<string, Value> {
  return Object.fromEntries(t.fields.map((c) => {
    const v = saved?.[c.name];
    if (c.type === 'yes') return [c.name, !!v];
    return [c.name, v == null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v)];
  }));
}

const DESTINATION = new Set(['ip', 'url', 'address', 'list']);
/** Como el núcleo (auditoría 0.2): si cambió adónde se conecta, los secretos guardados no se usan; hay que escribirlos de nuevo. */
export function otherDestination(t: Pick<E['ConnectorType'], 'fields'>, values: Record<string, Value | undefined>, saved: Record<string, unknown> | undefined): boolean {
  if (!saved) return false;
  const now = buildBlock({ fields: t.fields, secrets: [] }, values, {}).fields;
  return t.fields.some((c) => DESTINATION.has(c.type) && JSON.stringify(now[c.name] ?? null) !== JSON.stringify(saved[c.name] ?? null));
}
