import { di, idioma, REGION } from '#lib/idioma/idioma.svelte';
import { porIdioma } from '#lib/formato';
import type { E } from '#lib/api/cliente';
import { conSw } from './switches';

/** Cómo salió una corrida. «No se hizo» nunca se disfraza de hecha. */
export const COMO_SALIO: Record<E['CorridaProgramada']['resultado'], { icono: string; clase: string; dice: () => string }> = {
  hecha: { icono: 'ok', clase: 't-ok', dice: () => di('red.seHizo') }, fallo: { icono: 'caido', clase: 't-caido', dice: () => di('red.falloProgramada') },
  no_se_hizo: { icono: 'aviso', clase: 't-aviso', dice: () => di('red.noSeHizo') }, en_curso: { icono: 'reloj', clase: 'tenue', dice: () => di('red.corriendo') },
};
export const rutaProgramar = (puerto: string, sw?: string) => conSw('/red/programados', { puerto }, sw);

export const DIAS = ['lunes', 'martes', 'miercoles', 'jueves', 'viernes', 'sabado', 'domingo'] as const;
export const nombreDia = (d: string) => new Intl.DateTimeFormat(REGION[idioma.actual], { weekday: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + DIAS.indexOf(d as (typeof DIAS)[number])))); // 2024-01-01 fue lunes
const une = porIdioma((x) => new Intl.ListFormat(x, { type: 'conjunction' }));
/** Cuándo le toca, en la zona de la casa; si no es la de este aparato, la dice. Lo usan Programados y el simulacro de importar. */
export const diceCuando = (c: E['Cuando'], z: string) => (c.tipo === 'una' ? di('comun.unaVez', { cuando: new Intl.DateTimeFormat(REGION[idioma.actual], { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(`${c.fecha}T12:00:00Z`)), hora: c.hora }) : di('comun.cadaSemana', { dias: une().format((c.dias ?? []).map(nombreDia)), hora: c.hora })) + (z === Intl.DateTimeFormat().resolvedOptions().timeZone ? '' : ` (${z})`);
