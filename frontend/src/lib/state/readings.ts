// Reads used by several views: one key, one refresh group.
import { api, request } from '#lib/api/client';
import { use } from './resource.svelte';
import { joinPages } from '#lib/api/join';
import { language } from '#lib/language/language.svelte';

/** Every device, page by page (audit: they were cut at 500). */
export const allDevices = (stage?: 'retired') => joinPages((cursor) => request(api.GET('/devices', { params: { query: { limit: 500, cursor, stage } } })));
export const useDevices = () => use('devices', () => allDevices(), 'inventory');
/** The core sends them only if requested by their stage. */
export const useRetired = () => use('retired', () => allDevices('retired'), 'inventory');
export const useDiagram = () => use('diagram', () => request(api.GET('/network/diagrams/{diagram}', { params: { path: { diagram: 'main' } } })), 'inventory');
const readHome = () => request(api.GET('/home'));
let requestedHome: { t: number; language: string; p: ReturnType<typeof readHome> } | null = null;
/** Shared `GET /home`: what the view and the live feed request on opening, within 3 s of each other, goes once. Events bring whatever happens in between. */
export const homeNow = () => {
  if (!requestedHome || Date.now() - requestedHome.t > 3000 || requestedHome.language !== language.current) { /* it arrives translated: another language, another read */ const p = readHome(); p.catch(() => { if (requestedHome?.p === p) requestedHome = null; }); requestedHome = { t: Date.now(), language: language.current, p }; }
  return requestedHome.p;
};
/** On losing the session: what was read with another account is not reused. */
export const forgetHome = () => { requestedHome = null; };
export const useSummary = () => use('summary', homeNow, 'summary');
/** `sw`: the key, if it is not the main one. */
export const useSwitch = (sw?: string) => use(sw ? `switch@${sw}` : 'switch', () => request(api.GET('/network/switch', { params: { query: sw ? { switch: sw } : {} } })), 'switch');
/** The switches being read, the main one first. */
export const useSwitches = () => use('switches', () => request(api.GET('/network/switches')), 'switch');
export const usePending = () => use('pending', () => request(api.GET('/devices/pending')), 'inventory');
/** Opens a session on the controller (at most once a minute): only in Network › Wi-Fi. */
export const useBlocks = () => use('blocks', () => request(api.GET('/network/wifi/blocks')), 'blocks');
export const useFloors = () => use('floors', () => request(api.GET('/home/floors')), 'home');
export const useCatalogs = () => use('catalogs', () => request(api.GET('/devices/catalogs')));
