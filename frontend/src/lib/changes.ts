// Qué cambió, para leerlo: dos objetos del servidor → renglones con nombre y valor en el idioma activo. Sin JSON ni claves internas en pantalla.
import { tr } from '#lib/language/language.svelte';
import { value } from '#lib/language/values';
import { STAGE, type } from './format';

const FIELD: Record<string, string> = {
  get name() { return tr('common.name'); }, get type() { return tr('common.type'); }, get icon() { return tr('common.icon'); }, get model() { return tr('common.model'); }, get owner() { return tr('common.owner'); }, get stage() { return tr('common.stage'); }, get notes() { return tr('common.notes'); }, get location() { return tr('common.location'); }, get floor() { return tr('common.floor'); }, get x() { return tr('common.across'); }, get y() { return tr('common.along'); }, get angle() { return tr('common.angle'); }, get label() { return tr('common.label'); },
  get interfaces() { return tr('common.interface'); }, get ipMode() { return tr('common.ipMode'); }, get expectedIp() { return tr('common.expectedIp'); }, mac: 'MAC', get monitoring() { return tr('common.monitoring'); }, get port() { return tr('common.port'); }, get quality() { return tr('common.measuresQuality'); }, get offOnPurpose() { return tr('common.switchedOffPurpose'); },
  get networkRole() { return tr('common.networkRole'); }, get ap() { return tr('common.accessPoint2'); }, get syslogSender() { return tr('common.sendsSyslog'); }, get presence() { return tr('common.presence2'); }, get fixedPoint() { return tr('common.fixedPoint'); }, get rule() { return tr('common.rule'); }, get streams() { return tr('common.video'); }, get channel() { return tr('common.channel2'); }, get secret() { return tr('common.password'); }, get replaces() { return tr('common.replacesAnother'); },
  get series() { return tr('common.serialNumber'); }, get softwareOs() { return tr('common.system'); }, get softwareVersion() { return tr('common.version'); }, get purchase() { return tr('common.purchase'); }, get warranty() { return tr('common.warranty'); }, get labels() { return tr('common.tag'); }, get documents() { return tr('common.document'); },
  get user() { return tr('common.user'); }, get role() { return tr('common.role'); }, get active() { return tr('common.canSign'); }, get on() { return tr('common.light'); },
};
const VALUE: Record<string, string> = { dhcp: 'DHCP', get fixed() { return tr('common.static'); }, get reservation() { return tr('common.reserved'); }, get none() { return tr('common.none'); }, ping: 'ping', get tcp() { return tr('common.tcpPort'); }, get source() { return tr('common.ownSource'); }, get set() { return tr('common.set'); }, get missing() { return tr('common.missing'); }, get admin() { return tr('common.administrator2'); }, get viewer() { return tr('common.viewOnly'); } };
const SILENT = new Set(['id', 'revision', 'created', 'device']); // de la máquina

const de = (or: Record<string, string>, k: string) => (Object.hasOwn(or, k) ? or[k] : undefined);
export interface Change { k: string; a: string; d: string }
const isObject = (x: unknown): x is Record<string, unknown> => !!x && typeof x === 'object';
export const fieldName = (k: string) => (Object.hasOwn(FIELD, k) ? FIELD[k]! : undefined) ?? (k[0]!.toUpperCase() + k.slice(1)).replace(/([a-z])([A-Z])/g, '$1 $2');

function sheets(x: Record<string, unknown>, before = ''): Map<string, string> {
  const r = new Map<string, string>();
  for (const [k, v] of Object.entries(x)) {
    if (SILENT.has(k) || v == null || v === '') continue;
    const n = before ? `${before}, ${fieldName(k).replace(/^[A-ZÁÉÍÓÚ](?=[a-zñ ])/, (c) => c.toLowerCase())}` : fieldName(k);
    if (Array.isArray(v)) {
      v.forEach((e, i) => {
        if (!isObject(e)) { r.set(`${n} ${i + 1}`, String(e)); return; }
        const which = String(e.mac ?? (e.channel ? tr('common.channel', { channel: e.channel as number }) : v.length > 1 ? i + 1 : '')); // la MAC dice cuál es aunque cambie de lugar en la lista
        r.set(`${n} ${which}`.trim(), tr('common.present'));
        for (const [a, b] of sheets({ ...e, mac: null, channel: null }, `${n} ${which}`.trim())) r.set(a, b);
      });
    } else if (isObject(v)) for (const [a, b] of sheets(v, n)) r.set(a, b);
    else r.set(n, v === true ? tr('common.yes') : v === false ? tr('common.no') : k === 'type' && !before ? type(String(v)) : k === 'replaces' ? tr('common.yes') : (de(VALUE, String(v)) ?? de(STAGE, String(v)) ?? String(v)));
  }
  return r;
}

/** Solo lo distinto. Un alta o un borrado completos no se enlistan: su renglón ya lo dice. */
export function changes(before: unknown, after: unknown): Change[] {
  if (!isObject(before) || !isObject(after)) return [];
  const a = sheets(before), d = sheets(after), r: Change[] = [];
  for (const k of new Set([...a.keys(), ...d.keys()])) if (a.get(k) !== d.get(k)) r.push({ k, a: a.get(k) ?? '—', d: d.get(k) ?? '—' });
  return r;
}

const read = (t: string | null): unknown => { if (t === null || !/^[[{]/.test(t)) return t; try { return JSON.parse(t); } catch { return t; } };
/** Los de la bitácora llegan como texto, a veces con un objeto adentro. */
export function auditEntryChanges(before: string | null, after: string | null): Change[] {
  const a = read(before), d = read(after);
  if (isObject(a) || isObject(d)) return changes(a, d);
  return before === null && after === null ? [] : [{ k: '', a: value(before) ?? '—', d: value(after) ?? '—' }];
}
