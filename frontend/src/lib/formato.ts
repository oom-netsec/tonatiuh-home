// Cifras, fechas y nombres en el idioma activo.
import { di, idioma, REGION } from '#lib/idioma/idioma.svelte';
/** Un formato de Intl por idioma: se arma la primera vez que se usa y cambia con el idioma. */
export function porIdioma<T>(arma: (region: string) => T): () => T {
  const hechos = new Map<string, T>();
  return () => { const r = REGION[idioma.actual]; let f = hechos.get(r); if (f === undefined) hechos.set(r, (f = arma(r))); return f; };
}
export const fechas = (o: Intl.DateTimeFormatOptions) => { const f = porIdioma((r) => new Intl.DateTimeFormat(r, { hourCycle: 'h23', ...o })); return { format: (d: Date | number) => f().format(d) }; };
const nf = (d: number) => porIdioma((r) => new Intl.NumberFormat(r, { minimumFractionDigits: d, maximumFractionDigits: d }));
const N = [nf(0), nf(1), nf(2)];
export const num = (v: number | null | undefined, d = 0) => (v == null ? '—' : N[d]!().format(v));

/** bit/s → cifra y unidad por separado, para poder correr la cifra */
export function tasa(bps: number | null | undefined): { v: number | null; d: number; u: string } {
  if (bps == null) return { v: null, d: 0, u: 'Mb/s' };
  if (bps >= 1e9) return { v: bps / 1e9, d: 2, u: 'Gb/s' };
  if (bps >= 1e7) return { v: bps / 1e6, d: 0, u: 'Mb/s' };
  if (bps >= 1e5) return { v: bps / 1e6, d: 1, u: 'Mb/s' };
  return { v: bps / 1e3, d: 0, u: 'kb/s' };
}
export const bps = (v: number | null | undefined) => { const t = tasa(v); return `${num(t.v, t.d)} ${t.u}`; };
export const bytes = (b: number) => (b >= 1e9 ? `${num(b / 1e9, 1)} GB` : b >= 1e6 ? `${num(b / 1e6, 1)} MB` : b >= 1e3 ? `${num(b / 1e3)} kB` : `${b} B`);

const fHora = fechas({ hour: '2-digit', minute: '2-digit' });
const fDia = fechas({ day: 'numeric', month: 'short' });
const fFecha = fechas({ weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
const fLarga = fechas({ day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
type Cuando = string | number | Date | null | undefined;
const dia = (d: Date) => d.toDateString();

export const hora = (c: Cuando) => (c == null ? '—' : fHora.format(new Date(c)));
export const fechaCorta = (c: Cuando) => (c == null ? '—' : fDia.format(new Date(c)).replace('.', ''));
export const fecha = (c: Cuando) => (c == null ? '—' : fFecha.format(new Date(c)).replaceAll('.', ''));
export const fechaLarga = (c: Cuando) => (c == null ? '—' : fLarga.format(new Date(c)).replaceAll('.', ''));
/** Hoy: la hora; antes: día y hora */
export const momento = (c: Cuando) => (c == null ? '—' : dia(new Date(c)) === dia(new Date()) ? fHora.format(new Date(c)) : `${fechaCorta(c)}, ${hora(c)}`);

export function duracion(min: number): string {
  if (min < 1) return di('comun.menos1Min');
  min = Math.round(min); // antes de partirlo: si no, sale «23 h 60 min»
  if (min < 60) return `${min} min`;
  if (min < 1440) { const h = Math.floor(min / 60), m = min % 60; return m ? `${h} h ${m} min` : `${h} h`; }
  const horas = Math.round(min / 60), d = Math.floor(horas / 24), h = horas % 24;
  return h ? `${d} d ${h} h` : `${d} d`;
}
export function hace(c: Cuando, ahora = Date.now()): string {
  if (c == null) return di('comun.nunca');
  const m = (ahora - new Date(c).getTime()) / 60_000;
  return m < 1 ? di('comun.ahora') : di('comun.hace', { duracion: duracion(m) });
}
/** Suma de lo medido; nulo si nada se midió (la primera lectura del switch no trae tasas). */
export const sumar = (l: (number | null | undefined)[]): number | null => { const m = l.filter((v): v is number => v != null); return m.length ? m.reduce((a, b) => a + b, 0) : null; };
/** Lo que no se midió se dice; nunca es cero. */
export const sinDato = () => di('comun.sinDato');
export const bandaCanal = (c: { banda: string | null; canal: number | null }) => [c.banda, c.canal && di('comun.canal', { canal: c.canal })].filter(Boolean).join(', ') || sinDato();
export const buscable = (s: string) => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();
export const mayus = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export const ESTADO = { get ok() { return di('comun.linea'); }, get aviso() { return di('comun.aviso'); }, get caido() { return di('comun.caido'); }, get desconocido() { return di('comun.sinDato2'); } } as const;
export const ETAPA = { get nuevo() { return di('comun.nuevo'); }, get aprobado() { return di('comun.aprobado'); }, get en_uso() { return di('comun.uso'); }, get retirado() { return di('comun.retirado'); } } as const;
/** Los de /equipos/catalogos, ni uno más. */
export const TIPOS: Record<string, string> = {
  get internet() { return di('comun.internet'); }, get modem() { return di('comun.modem'); }, get switch() { return di('comun.switch'); }, get controlador() { return di('comun.controlador'); }, get ap() { return di('comun.puntoAcceso2'); }, get router() { return di('comun.router'); }, get camara() { return di('comun.camara'); }, get dvr() { return di('comun.grabador'); }, get servidor() { return di('comun.servidor'); }, get computadora() { return di('comun.computadora'); }, get laptop() { return di('comun.laptop'); },
  get telefono() { return di('comun.telefono'); }, get tableta() { return di('comun.tableta'); }, get tv() { return di('comun.television'); }, get bocina() { return di('comun.bocina'); }, get impresora() { return di('comun.impresora'); }, get impresora3d() { return di('comun.impresora3d'); }, get lavadora() { return di('comun.lavadora'); }, get enchufe() { return di('comun.enchufe'); }, get consola() { return di('comun.consola'); }, get iot() { return di('comun.aparatoConectado'); }, get otro() { return di('comun.otro'); },
};
export const tipo = (t: string) => (Object.hasOwn(TIPOS, t) ? TIPOS[t]! : mayus(t));

/** 169.254.x.x se la pone el aparato cuando nadie le da una: no sirve para llegar a él. */
export const ipUtil = (ip: string | null | undefined) => (ip && !ip.startsWith('169.254.') ? ip : null);
type ConIp = { ip: string | null; ipEsperada: string | null; modoIp: string };
/** La dirección de un equipo (contrato 1.4): la que le toca si la tiene puesta, o la que se ve. `veEn`: se ve en otra. `nota`: no se ve, es solo la que le toca. */
export function direccion(is: ConIp[]): { ip: string; nota: string | null; veEn: string | null } | null {
  const i = is.find((x) => ipUtil(x.ip)) ?? is.find((x) => x.ipEsperada), viva = ipUtil(i?.ip);
  if (!i) return null;
  return { ip: i.ipEsperada ?? viva!, nota: viva ? null : i.modoIp === 'reserva' ? di('comun.reserva') : di('comun.fija'), veEn: viva && i.ipEsperada && i.ipEsperada !== viva ? viva : null };
}
export const direccionTexto = (is: ConIp[]) => { const d = direccion(is); return d ? [d.ip, d.nota, d.veEn && di('comun.ve', { veEn: d.veEn })].filter(Boolean).join(' ') : di('comun.sinIp'); };
/** Velocidad de un cliente Wi-Fi (1.19, con decimales): un decimal debajo de 10 Mb/s, entero desde 10. */
export const velocidad = (v: number | null | undefined): string | null => { if (v == null) return null; const r = Math.round(v * 10) / 10; return `${num(r, r < 10 ? 1 : 0)} Mb/s`; };
