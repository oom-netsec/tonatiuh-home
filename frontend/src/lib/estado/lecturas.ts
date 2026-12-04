// Lecturas que usan varias vistas: una clave, un grupo de refresco.
import { api, pedir } from '#lib/api/cliente';
import { usar } from './recurso.svelte';
import { idioma } from '#lib/idioma/idioma.svelte';

export const usarEquipos = () => usar('equipos', async () => (await pedir(api.GET('/equipos', { params: { query: { limite: 500 } } }))).datos, 'inventario');
/** El núcleo los manda solo si se piden por su etapa. */
export const usarRetirados = () => usar('retirados', async () => (await pedir(api.GET('/equipos', { params: { query: { limite: 500, etapa: 'retirado' } } }))).datos, 'inventario');
export const usarDiagrama = () => usar('diagrama', () => pedir(api.GET('/red/diagramas/{diagrama}', { params: { path: { diagrama: 'principal' } } })), 'inventario');
const leerCasa = () => pedir(api.GET('/casa'));
let casaPedida: { t: number; idioma: string; p: ReturnType<typeof leerCasa> } | null = null;
/** `GET /casa` compartido: lo que piden la vista y el vivo al abrir, juntos en 3 s, va una vez. Lo que pase en medio lo traen los eventos. */
export const casaAhora = () => {
  if (!casaPedida || Date.now() - casaPedida.t > 3000 || casaPedida.idioma !== idioma.actual) { /* ya viene traducida: otro idioma, otra lectura */ const p = leerCasa(); p.catch(() => { if (casaPedida?.p === p) casaPedida = null; }); casaPedida = { t: Date.now(), idioma: idioma.actual, p }; }
  return casaPedida.p;
};
/** Al perder la sesión: lo leído con otra cuenta no se reusa. */
export const olvidarCasa = () => { casaPedida = null; };
export const usarResumen = () => usar('resumen', casaAhora, 'resumen');
/** `sw`: la clave, si no es el principal (contrato 1.12). */
export const usarSwitch = (sw?: string) => usar(sw ? `switch@${sw}` : 'switch', () => pedir(api.GET('/red/switch', { params: { query: sw ? { switch: sw } : {} } })), 'switch');
/** Los switches que se leen, el principal primero (contrato 1.12). */
export const usarSwitches = () => usar('switches', () => pedir(api.GET('/red/switches')), 'switch');
export const usarPorAprobar = () => usar('por-aprobar', () => pedir(api.GET('/equipos/por-aprobar')), 'inventario');
/** Le abre sesión al controlador (a lo más una vez por minuto): solo en Red › Wi-Fi. */
export const usarBloqueos = () => usar('bloqueos', () => pedir(api.GET('/red/wifi/bloqueos')), 'bloqueos');
export const usarPisos = () => usar('pisos', () => pedir(api.GET('/casa/pisos')));
export const usarCatalogos = () => usar('catalogos', () => pedir(api.GET('/equipos/catalogos')));
