// Qué cambió, para leerlo: dos objetos del servidor → renglones con nombre y valor en el idioma activo. Sin JSON ni claves internas en pantalla.
import { di } from '#lib/idioma/idioma.svelte';
import { valor } from '#lib/idioma/valores';
import { ETAPA, tipo } from './formato';

const CAMPO: Record<string, string> = {
  get nombre() { return di('comun.nombre'); }, get tipo() { return di('comun.tipo'); }, get icono() { return di('comun.icono'); }, get modelo() { return di('comun.modelo'); }, get dueno() { return di('comun.dueno'); }, get etapa() { return di('comun.etapa'); }, get notas() { return di('comun.notas'); }, get lugar() { return di('comun.lugar'); }, get piso() { return di('comun.piso'); }, get x() { return di('comun.ancho'); }, get y() { return di('comun.largo'); }, get angulo() { return di('comun.angulo'); }, get etiqueta() { return di('comun.letrero'); },
  get interfaces() { return di('comun.interfaz'); }, get modoIp() { return di('comun.modoIp'); }, get ipEsperada() { return di('comun.ipEsperada'); }, mac: 'MAC', get vigilancia() { return di('comun.vigilancia'); }, get puerto() { return di('comun.puerto'); }, get calidad() { return di('comun.mideCalidad'); }, get seApagaAProposito() { return di('comun.apagaProposito'); },
  get rolRed() { return di('comun.papelRed'); }, get ap() { return di('comun.puntoAcceso'); }, get emisorSyslog() { return di('comun.mandaSyslog'); }, get presencia() { return di('comun.presenciaMin'); }, get puntoFijo() { return di('comun.puntoFijo'); }, get regla() { return di('comun.regla'); }, get flujos() { return di('comun.video'); }, get canal() { return di('comun.canalPalabra'); }, get secreto() { return di('comun.contrasena'); }, get reemplazaA() { return di('comun.reemplazaOtro'); },
  get serie() { return di('comun.serie'); }, get softwareSO() { return di('comun.sistema'); }, get softwareVersion() { return di('comun.version'); }, get compra() { return di('comun.compra'); }, get garantia() { return di('comun.garantia'); }, get etiquetas() { return di('comun.etiquetas'); }, get documentos() { return di('comun.documentos'); },
  get usuario() { return di('comun.usuario'); }, get rol() { return di('comun.papel'); }, get activo() { return di('comun.puedeEntrar'); }, get encendida() { return di('comun.luz'); },
};
const VALOR: Record<string, string> = { dhcp: 'DHCP', get fija() { return di('comun.fija'); }, get reserva() { return di('comun.reserva'); }, get ninguna() { return di('comun.ninguna'); }, ping: 'ping', get tcp() { return di('comun.puertoTcp'); }, get fuente() { return di('comun.propiaFuente'); }, get puesto() { return di('comun.puesta'); }, get falta() { return di('comun.falta'); }, get admin() { return di('comun.administraMin'); }, get lector() { return di('comun.soloVe'); } };
const CALLADOS = new Set(['id', 'revision', 'creado', 'equipo']); // de la máquina

const de = (o: Record<string, string>, k: string) => (Object.hasOwn(o, k) ? o[k] : undefined);
export interface Cambio { k: string; a: string; d: string }
const esObjeto = (x: unknown): x is Record<string, unknown> => !!x && typeof x === 'object';
export const nombreCampo = (k: string) => (Object.hasOwn(CAMPO, k) ? CAMPO[k]! : undefined) ?? (k[0]!.toUpperCase() + k.slice(1)).replace(/([a-z])([A-Z])/g, '$1 $2');

function hojas(x: Record<string, unknown>, antes = ''): Map<string, string> {
  const r = new Map<string, string>();
  for (const [k, v] of Object.entries(x)) {
    if (CALLADOS.has(k) || v == null || v === '') continue;
    const n = antes ? `${antes}, ${nombreCampo(k).replace(/^[A-ZÁÉÍÓÚ](?=[a-zñ ])/, (c) => c.toLowerCase())}` : nombreCampo(k);
    if (Array.isArray(v)) {
      v.forEach((e, i) => {
        if (!esObjeto(e)) { r.set(`${n} ${i + 1}`, String(e)); return; }
        const cual = String(e.mac ?? (e.canal ? di('comun.canal', { canal: e.canal as number }) : v.length > 1 ? i + 1 : '')); // la MAC dice cuál es aunque cambie de lugar en la lista
        r.set(`${n} ${cual}`.trim(), di('comun.esta'));
        for (const [a, b] of hojas({ ...e, mac: null, canal: null }, `${n} ${cual}`.trim())) r.set(a, b);
      });
    } else if (esObjeto(v)) for (const [a, b] of hojas(v, n)) r.set(a, b);
    else r.set(n, v === true ? di('comun.si') : v === false ? di('comun.no') : k === 'tipo' && !antes ? tipo(String(v)) : k === 'reemplazaA' ? di('comun.si') : (de(VALOR, String(v)) ?? de(ETAPA, String(v)) ?? String(v)));
  }
  return r;
}

/** Solo lo distinto. Un alta o un borrado completos no se enlistan: su renglón ya lo dice. */
export function cambios(antes: unknown, despues: unknown): Cambio[] {
  if (!esObjeto(antes) || !esObjeto(despues)) return [];
  const a = hojas(antes), d = hojas(despues), r: Cambio[] = [];
  for (const k of new Set([...a.keys(), ...d.keys()])) if (a.get(k) !== d.get(k)) r.push({ k, a: a.get(k) ?? '—', d: d.get(k) ?? '—' });
  return r;
}

const leer = (t: string | null): unknown => { if (t === null || !/^[[{]/.test(t)) return t; try { return JSON.parse(t); } catch { return t; } };
/** Los de la bitácora llegan como texto, a veces con un objeto adentro. */
export function cambiosDeAsiento(antes: string | null, despues: string | null): Cambio[] {
  const a = leer(antes), d = leer(despues);
  if (esObjeto(a) || esObjeto(d)) return cambios(a, d);
  return antes === null && despues === null ? [] : [{ k: '', a: valor(antes) ?? '—', d: valor(despues) ?? '—' }];
}
