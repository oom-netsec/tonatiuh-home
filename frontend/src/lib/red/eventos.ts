import { di } from '#lib/idioma/idioma.svelte';
import type { E } from '#lib/api/cliente';
import { conSw } from './switches';
/** Qué pasó, en palabras. */
export const que = (e: E['EventoRed']): string => ({ nuevo: di('red.nuncaVistoEntro', { a: e.a }), conecta: di('red.entro', { a: e.a }), desconecta: di('red.salio', { de: e.de }), roaming: di('red.salto', { de: e.de, a: e.a }), puerto: di('red.paso', { de: e.de, a: e.a }), velocidad: di('red.cambioMbS', { de: e.de, a: e.a }), poe: di('red.poe2', { de: e.de ?? '?', a: e.a }), mac_nueva: di('red.aparecio', { a: e.a }), mac_movida: di('red.movio', { de: e.de, a: e.a }) })[e.tipo];
export const esMac = (t: string) => /^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(t);
const DE_PUERTO = new Set(['puerto', 'velocidad', 'poe']);
/** A dónde lleva: su equipo, la historia de su MAC o su puerto (en su switch, se llame como se llame). */
export const ligaDe = (e: E['EventoRed']) => (e.equipo ? `/equipos/${e.equipo}` : esMac(e.objeto) ? `/red/expediente/${e.objeto}` : DE_PUERTO.has(e.tipo) ? conSw('/red/switch', { puerto: e.objeto }, e.switch) : null);
