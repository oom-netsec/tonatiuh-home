// Lecturas que usan varias vistas: una clave, un grupo de refresco.
import { api, request } from '#lib/api/client';
import { use } from './resource.svelte';
import { joinPages } from '#lib/api/join';
import { language } from '#lib/language/language.svelte';

/** Every device, page by page (audit: they were cut at 500). */
export const allDevices = (stage?: 'retired') => joinPages((cursor) => request(api.GET('/devices', { params: { query: { limit: 500, cursor, stage } } })));
export const useDevices = () => use('devices', () => allDevices(), 'inventory');
/** El núcleo los manda solo si se piden por su etapa. */
export const useRetired = () => use('retired', () => allDevices('retired'), 'inventory');
export const useDiagram = () => use('diagram', () => request(api.GET('/network/diagrams/{diagram}', { params: { path: { diagram: 'main' } } })), 'inventory');
const readHome = () => request(api.GET('/home'));
let requestedHome: { t: number; language: string; p: ReturnType<typeof readHome> } | null = null;
/** `GET /casa` compartido: lo que piden la vista y el vivo al abrir, juntos en 3 s, va una vez. Lo que pase en medio lo traen los eventos. */
export const homeNow = () => {
  if (!requestedHome || Date.now() - requestedHome.t > 3000 || requestedHome.language !== language.current) { /* ya viene traducida: otro idioma, otra lectura */ const p = readHome(); p.catch(() => { if (requestedHome?.p === p) requestedHome = null; }); requestedHome = { t: Date.now(), language: language.current, p }; }
  return requestedHome.p;
};
/** Al perder la sesión: lo leído con otra cuenta no se reusa. */
export const forgetHome = () => { requestedHome = null; };
export const useSummary = () => use('summary', homeNow, 'summary');
/** `sw`: la clave, si no es el principal. */
export const useSwitch = (sw?: string) => use(sw ? `switch@${sw}` : 'switch', () => request(api.GET('/network/switch', { params: { query: sw ? { switch: sw } : {} } })), 'switch');
/** Los switches que se leen, el principal primero. */
export const useSwitches = () => use('switches', () => request(api.GET('/network/switches')), 'switch');
export const usePending = () => use('pending', () => request(api.GET('/devices/pending')), 'inventory');
/** Le abre sesión al controlador (a lo más una vez por minuto): solo en Red › Wi-Fi. */
export const useBlocks = () => use('blocks', () => request(api.GET('/network/wifi/blocks')), 'blocks');
export const useFloors = () => use('floors', () => request(api.GET('/home/floors')), 'home');
export const useCatalogs = () => use('catalogs', () => request(api.GET('/devices/catalogs')));
