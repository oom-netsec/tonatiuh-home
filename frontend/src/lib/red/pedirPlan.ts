// Lo que se manda de un plan de puerto: siempre con PIN; lo escrito y lo leído lo dice el plan (evento `plan`).
import { di } from '#lib/idioma/idioma.svelte';
import { api, Falla, pedir, type E } from '#lib/api/cliente';
import { curso, nombrar, PLANTILLA } from '#lib/estado/curso.svelte';
import { refrescar } from '#lib/estado/recurso.svelte';
import { ui } from '#lib/estado/ui.svelte';
import { deSw } from './switches';

type Campos = { descripcion: string | null; vlan: number | null };
const llego = (x: E['PlanEstado']) => { curso.llega(x); refrescar('planes'); };
/** Si el núcleo dice que ya no (409), lo que se ofrece cambió: se vuelve a leer. */
const mandar = async (p: E['PlanEstado'], que: Promise<E['PlanEstado']>) => {
  try { llego(await curso.mandar(nombrar(p), que, true)); } catch (f) { if (f instanceof Falla && f.estado === 409) refrescar('planes'); throw f; }
};
/** Lo que Tonatiuh sí cambió ahí: es lo que se regresaría. */
const cambio = (p: E['PlanEstado'], id: string) => p.renglones.some((r) => r.id === id && r.hace === 'tonatiuh' && r.resultado === 'quedo' && r.cuando !== null && r.antes !== r.despues);

export function aplicar(s: E['Simulacro'], campos: Campos, alCambiar: () => void, sw?: string) {
  const nombre = di('comun.accionEn', { accion: PLANTILLA[s.plantilla](), puerto: s.puerto });
  ui.pin = {
    titulo: nombre, texto: di('red.aplicaSoloTonatiuh'), boton: di('red.aplicar'), peligro: s.corta, aviso: s.corta ? di('red.puedeCortar') : null, bloqueo: () => curso.motivo,
    hacer: async (pin, confirmado) => {
      try {
        llego(await curso.mandar(nombre, pedir(api.POST('/red/switch/puertos/{puerto}/plan', { params: { path: { puerto: s.puerto }, query: deSw(sw), header: { 'X-Pin': pin } }, body: { plantilla: s.plantilla, ...campos, huella: s.huella!, confirmado } })), true));
      } catch (f) { if (f instanceof Falla && (f.codigo === 'cambio' || f.codigo === 'sin_config')) alCambiar(); throw f; }
    },
  };
}

/** `deTodosModos`: falta comprobar algo de lo que se pega. */
export function prender(p: E['PlanEstado'], deTodosModos: boolean, faltan: string[]) {
  ui.pin = {
    titulo: `${di('red.prenderPuerto')}: ${p.puerto}`, texto: di('red.prenderUltimo'), boton: deTodosModos ? di('red.prenderDeTodosModos') : di('red.prenderPuerto'), peligro: deTodosModos, bloqueo: () => curso.motivo,
    aviso: deTodosModos ? di('red.quedaSin', { faltan: faltan.join(', ') }) : null,
    hacer: (pin, confirmado) => mandar(p, pedir(api.POST('/red/planes/{plan}/prender', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmado, deTodosModos } }))),
  };
}

export function deshacer(p: E['PlanEstado']) {
  ui.pin = {
    titulo: `${di('red.deshacer')}: ${nombrar(p)}`, texto: di('red.deshaceSoloTonatiuh'), boton: di('red.deshacer'), peligro: true, bloqueo: () => curso.motivo,
    aviso: [cambio(p, 'prender') && di('red.deshacerApaga'), cambio(p, 'poe') && di('red.deshacerEnergia')].filter(Boolean).join(' ') || null,
    hacer: (pin, confirmado) => mandar(p, pedir(api.POST('/red/planes/{plan}/deshacer', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmado } }))),
  };
}

/** Un plan que no se sabe cómo quedó, o que no se pudo regresar. */
export function regresar(p: E['PlanEstado']) {
  ui.pin = {
    titulo: `${di('red.regresar')}: ${nombrar(p)}`, texto: di('red.regresaMirando'), boton: di('red.regresar'), peligro: true, bloqueo: () => curso.motivo, aviso: di('red.regresarPuedeCortar'),
    hacer: (pin, confirmado) => mandar(p, pedir(api.POST('/red/planes/{plan}/regresar', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } }, body: { confirmado } }))),
  };
}

export function darPorBueno(p: E['PlanEstado']) {
  ui.pin = {
    titulo: `${di('red.darPorBueno')}: ${nombrar(p)}`, texto: di('red.darPorBuenoNota'), boton: di('red.darPorBueno'),
    hacer: async (pin) => {
      try { curso.llega(await pedir(api.POST('/red/planes/{plan}/dar-por-bueno', { params: { path: { plan: p.id }, header: { 'X-Pin': pin } } }))); } finally { refrescar('planes'); }
    },
  };
}

/** Sin cerrar y con algo que regresar: en ese puerto no se acepta otro. */
export const sinCerrar = (p: E['PlanEstado']) => p.fase !== 'en_curso' && !p.cerrado && (p.fase === 'fallo' || p.fase === 'revisar' || p.puede.includes('deshacer') || p.puede.includes('regresar'));

export const comprobar = async (p: E['PlanEstado']) => { try { llego(await pedir(api.POST('/red/planes/{plan}/comprobar', { params: { path: { plan: p.id } } }))); } catch (f) { if (f instanceof Falla && f.estado === 409) refrescar('planes'); throw f; } }; // en la franja sale como tarea: leer la configuración
