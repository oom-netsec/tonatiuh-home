// Numbers, dates and names in the active language.
import { tr, language, REGION } from '#lib/language/language.svelte';
/** One Intl format per language: built on first use and changed with the language. */
export function byLanguage<T>(builds: (region: string) => T): () => T {
  const done = new Map<string, T>();
  return () => { const r = REGION[language.current]; let f = done.get(r); if (f === undefined) done.set(r, (f = builds(r))); return f; };
}
export const dates = (or: Intl.DateTimeFormatOptions) => { const f = byLanguage((r) => new Intl.DateTimeFormat(r, { hourCycle: 'h23', ...or })); return { format: (d: Date | number) => f().format(d) }; };
const nf = (d: number) => byLanguage((r) => new Intl.NumberFormat(r, { minimumFractionDigits: d, maximumFractionDigits: d }));
const N = [nf(0), nf(1), nf(2)];
export const num = (v: number | null | undefined, d = 0) => (v == null ? '—' : N[d]!().format(v));

/** bit/s → number and unit apart, so the number can roll */
export function rate(bps: number | null | undefined): { v: number | null; d: number; u: string } {
  if (bps == null) return { v: null, d: 0, u: 'Mb/s' };
  if (bps >= 1e9) return { v: bps / 1e9, d: 2, u: 'Gb/s' };
  if (bps >= 1e7) return { v: bps / 1e6, d: 0, u: 'Mb/s' };
  if (bps >= 1e5) return { v: bps / 1e6, d: 1, u: 'Mb/s' };
  return { v: bps / 1e3, d: 0, u: 'kb/s' };
}
export const bps = (v: number | null | undefined) => { const t = rate(v); return `${num(t.v, t.d)} ${t.u}`; };
export const bytes = (b: number) => (b >= 1e9 ? `${num(b / 1e9, 1)} GB` : b >= 1e6 ? `${num(b / 1e6, 1)} MB` : b >= 1e3 ? `${num(b / 1e3)} kB` : `${b} B`);

const fHour = dates({ hour: '2-digit', minute: '2-digit' });
const fDay = dates({ day: 'numeric', month: 'short' });
const fDate = dates({ weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
const fLong = dates({ day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
type When = string | number | Date | null | undefined;
const day = (d: Date) => d.toDateString();

export const hour = (c: When) => (c == null ? '—' : fHour.format(new Date(c)));
export const shortDate = (c: When) => (c == null ? '—' : fDay.format(new Date(c)).replace('.', ''));
export const date = (c: When) => (c == null ? '—' : fDate.format(new Date(c)).replaceAll('.', ''));
export const longDate = (c: When) => (c == null ? '—' : fLong.format(new Date(c)).replaceAll('.', ''));
/** Today: the time; earlier: day and time */
export const moment = (c: When) => (c == null ? '—' : day(new Date(c)) === day(new Date()) ? fHour.format(new Date(c)) : `${shortDate(c)}, ${hour(c)}`);

export function duration(min: number): string {
  if (min < 1) return tr('common.under1Min');
  min = Math.round(min); // before splitting it: otherwise it gives «23 h 60 min»
  if (min < 60) return `${min} min`;
  if (min < 1440) { const h = Math.floor(min / 60), m = min % 60; return m ? `${h} h ${m} min` : `${h} h`; }
  const hours = Math.round(min / 60), d = Math.floor(hours / 24), h = hours % 24;
  return h ? `${d} d ${h} h` : `${d} d`;
}
export function ago(c: When, now = Date.now()): string {
  if (c == null) return tr('common.never');
  const m = (now - new Date(c).getTime()) / 60_000;
  return m < 1 ? tr('common.now') : tr('common.ago', { duration: duration(m) });
}
/** Sum of what was measured; null if nothing was (the switch's first reading has no rates). */
export const sum = (l: (number | null | undefined)[]): number | null => { const m = l.filter((v): v is number => v != null); return m.length ? m.reduce((a, b) => a + b, 0) : null; };
/** What was not measured is said so; it is never zero. */
export const noValue = () => tr('common.noData');
export const channelBand = (c: { band: string | null; channel: number | null }) => [c.band, c.channel && tr('common.channel', { channel: c.channel })].filter(Boolean).join(', ') || noValue();
export const searchable = (s: string) => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();
export const caps = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export const STATE = { get ok() { return tr('common.online'); }, get warning() { return tr('common.warning'); }, get down() { return tr('common.down'); }, get unknown() { return tr('common.noData3'); } } as const;
export const STAGE = { get new() { return tr('common.new'); }, get approved() { return tr('common.approved'); }, get in_use() { return tr('common.use'); }, get retired() { return tr('common.retired'); } } as const;
/** The ones in /devices/catalogs, not one more. */
export const TYPES: Record<string, string> = {
  get internet() { return tr('common.internet'); }, get modem() { return tr('common.modem'); }, get switch() { return tr('common.switch'); }, get controller() { return tr('common.controller'); }, get ap() { return tr('common.accessPoint3'); }, get router() { return tr('common.router'); }, get camera() { return tr('common.camera'); }, get dvr() { return tr('common.recorder'); }, get server() { return tr('common.server'); }, get computer() { return tr('common.computer'); }, get laptop() { return tr('common.laptop'); },
  get phone() { return tr('common.phone'); }, get tablet() { return tr('common.tablet'); }, get tv() { return tr('common.tv'); }, get speaker() { return tr('common.speaker'); }, get printer() { return tr('common.printer'); }, get printer3d() { return tr('common.n3dPrinter'); }, get washer() { return tr('common.washingMachine'); }, get plug() { return tr('common.smartPlug'); }, get console() { return tr('common.gameConsole'); }, get iot() { return tr('common.connectedDevice'); }, get other() { return tr('common.other'); },
};
export const type = (t: string) => (Object.hasOwn(TYPES, t) ? TYPES[t]! : caps(t));

/** 169.254.x.x is what a device gives itself when nobody gives it one: it can't be used to reach it. */
export const ipUtil = (ip: string | null | undefined) => (ip && !ip.startsWith('169.254.') ? ip : null);
type WithIp = { ip: string | null; expectedIp: string | null; ipMode: string };
/** A device's address: the expected one if it has one set, or the one seen. `seenAt`: seen at another. `note`: not seen, it is only the expected one. */
export function address(is: WithIp[]): { ip: string; note: string | null; seenAt: string | null } | null {
  const i = is.find((x) => ipUtil(x.ip)) ?? is.find((x) => x.expectedIp), live = ipUtil(i?.ip);
  if (!i) return null;
  return { ip: i.expectedIp ?? live!, note: live ? null : i.ipMode === 'reservation' ? tr('common.reserved') : tr('common.static'), seenAt: live && i.expectedIp && i.expectedIp !== live ? live : null };
}
export const addressText = (is: WithIp[]) => { const d = address(is); return d ? [d.ip, d.note, d.seenAt && tr('common.sees', { seenAt: d.seenAt })].filter(Boolean).join(' ') : tr('common.noIp'); };
/** Speed of a Wi-Fi client (1.19, with decimals): one decimal below 10 Mb/s, whole from 10. */
export const speed = (v: number | null | undefined): string | null => { if (v == null) return null; const r = Math.round(v * 10) / 10; return `${num(r, r < 10 ? 1 : 0)} Mb/s`; };

/** An audit line without its « (revision <uuid>)» suffix: the number tells the reader nothing. Old rows say «revisión». */
export const withoutRevision = (t: string) => t.replace(/ \(revisi[oó]n [0-9a-f-]{36}\)$/, '');
