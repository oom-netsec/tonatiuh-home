// «Add device» (contract 0.2): check a connector's fields and build the block that is sent. No texts: the views say what is wrong.
import type { E } from '#lib/api/client';

export type Value = string | boolean;
export type Failure = 'missing' | 'ip' | 'port' | 'url' | 'fingerprint' | 'mac' | 'address' | 'json' | 'key' | 'tooMany';

const IP = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
const STRUCTURE = new Set(['list', 'map', 'fields']);
const json = (s: string): unknown => { try { return JSON.parse(s); } catch { return undefined; } };
const object = (x: unknown) => !!x && typeof x === 'object' && !Array.isArray(x);

/** What is wrong with a value by its type; null if fine. An empty optional is fine. */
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

/** The block to test or save. A secret travels only if typed (text) or removed (null); one left alone stays. */
export function buildBlock(t: { fields: E['ConnectorField'][]; secrets: Pick<E['ConnectorType']['secrets'][number], 'name'>[] }, values: Record<string, Value | undefined>, secrets: Record<string, string | null | undefined>): E['NewConnectorBlock'] {
  const fields: Record<string, unknown> = {};
  for (const c of t.fields) {
    const v = values[c.name];
    if (c.type === 'yes') { if (v !== undefined) fields[c.name] = !!v; continue; }
    const s = String(v ?? '').trim();
    if (!s) continue;
    fields[c.name] = STRUCTURE.has(c.type) ? json(s) : c.type === 'port' && /^\d+$/.test(s) ? +s : c.type === 'fingerprint' ? s.replaceAll(':', '').toLowerCase() : s; // the core takes 64 hex, no colons
  }
  const s: Record<string, string | null> = {};
  const names = [...t.secrets.map((x) => x.name), ...t.fields.flatMap((c) => (c.items ? itemSecrets(c.items, rowsOf(values[c.name] ?? '')).map((x) => x.name) : []))];
  for (const n of names) { const v = secrets[n]; if (v === null || (typeof v === 'string' && v !== '')) s[n] = v; }
  return { fields, secrets: s };
}

/** What was saved, back in the fields for editing. Secrets never come back. */
export function valuesOf(t: Pick<E['ConnectorType'], 'fields'>, saved: Record<string, unknown> | undefined): Record<string, Value> {
  return Object.fromEntries(t.fields.map((c) => {
    const v = saved?.[c.name];
    if (c.type === 'yes') return [c.name, !!v];
    return [c.name, v == null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v)];
  }));
}

const DESTINATION = new Set(['ip', 'url', 'address', 'list']);
/** Like the core (audit 0.2): if where it connects changed, the saved secrets are not used; they must be typed again. */
export function otherDestination(t: Pick<E['ConnectorType'], 'fields'>, values: Record<string, Value | undefined>, saved: Record<string, unknown> | undefined): boolean {
  if (!saved) return false;
  const now = buildBlock({ fields: t.fields, secrets: [] }, values, {}).fields;
  return t.fields.some((c) => DESTINATION.has(c.type) && !c.items && JSON.stringify(now[c.name] ?? null) !== JSON.stringify(saved[c.name] ?? null)); // a list with items is judged per row (rowKept)
}

// A list field's elements (audit 0.4 K1): each row is asked field by field, and its secrets are named with its key.
export type Items = NonNullable<E['ConnectorField']['items']>;
export type Row = Record<string, string>;
const KEY = /^[a-z][a-z0-9-]{0,23}$/;
/** A `when` holds if the row's fields have those values (a missing one counts as its default). */
export const applies = (it: Items, when: Record<string, string> | undefined, r: Row) => !when || Object.entries(when).every(([k, v]) => (r[k] || it.fields.find((f) => f.name === k)?.default || '') === v);
/** The rows kept in a list field's value (JSON text, as the other structured fields). */
export function rowsOf(v: Value): Row[] {
  const l = json(String(v ?? ''));
  return Array.isArray(l) ? l.filter(object).map((r) => Object.fromEntries(Object.entries(r as object).map(([k, x]) => [k, String(x ?? '')]))) : [];
}
/** Back to the value: only what applies and is not empty; a port as a number. */
export const rowsValue = (it: Items, rows: Row[]) => JSON.stringify(rows.map((r) => Object.fromEntries(it.fields.filter((f) => r[f.name]?.trim() && applies(it, f.when, r)).map((f) => { const x = r[f.name]!.trim(); return [f.name, f.type === 'port' && /^\d+$/.test(x) ? +x : x]; }))));
/** The secrets each row asks for now: SNMP_{KEY}_USER with key core-2 → SNMP_CORE_2_USER. A row without a valid key asks none yet. */
export const itemSecrets = (it: Items, rows: Row[]) => rows.flatMap((r, row) => (KEY.test(r.key ?? '') ? it.secrets.filter((x) => applies(it, x.when, r)).map((x) => ({ ...x, row, name: x.name.replace('{KEY}', r.key!.toUpperCase().replaceAll('-', '_')) })) : []));
/** What is wrong, as [row, field, failure]. */
export function itemFaults(it: Items, rows: Row[]): [number, string, Failure][] {
  const out: [number, string, Failure][] = [];
  rows.forEach((r, i) => {
    if (i >= 8) out.push([i, 'key', 'tooMany']);
    for (const f of it.fields) {
      if (!applies(it, f.when, r)) continue;
      const x = (r[f.name] ?? '').trim();
      if (!x) { if (!f.optional) out.push([i, f.name, 'missing']); continue; }
      if (f.type === 'key' && (!KEY.test(x) || (f.reserved ?? []).includes(x) || // the core's own list (verification 0.4 VK5)
         rows.findIndex((o) => o.key?.trim() === x) !== i)) out.push([i, f.name, 'key']);
      else if (f.type === 'ip' || f.type === 'port') { const e = failure(f.type, x, true); if (e || (f.type === 'port' && !/^\d+$/.test(x))) out.push([i, f.name, e ?? 'port']); }
      else if (f.type === 'choice' && !f.choices?.includes(x)) out.push([i, f.name, 'missing']);
    }
  });
  return out;
}

/** Like the core (verification 0.4 VK8, connector.NeededItemSecrets): a row's destination is its key, its ip and port fields, and the
 * fields a secret's `when` depends on (snmp: host, port, version; privacy is not one). A row whose key keeps its destination keeps its
 * saved secrets; a new key, or one that points elsewhere, has to bring them. A missing field counts as its default. */
export function rowKept(it: Items, row: Row, saved: unknown): boolean {
  if (!Array.isArray(saved)) return false;
  const def = (n: string) => it.fields.find((f) => f.name === n)?.default ?? '';
  const was = saved.find((s) => object(s) && (s as Row).key === row.key?.trim()) as Record<string, unknown> | undefined;
  const dest = it.fields.filter((f) => f.type === 'ip' || f.type === 'port' || it.secrets.some((x) => x.when && f.name in x.when)).map((f) => f.name);
  return !!was && dest.every((n) => String(was[n] ?? def(n)).trim() === String(row[n] ?? '').trim() || (!row[n]?.trim() && String(was[n] ?? def(n)) === def(n)));
}
