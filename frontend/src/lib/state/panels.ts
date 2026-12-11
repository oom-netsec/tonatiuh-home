import { api, request } from '#lib/api/client';
import { use } from './resource.svelte';

/** The account's panels. */
export const usePanels = () => use('panels', () => request(api.GET('/panels')), 'panel');
/** The one opened on entry, once per account and per page load. */
let open = '';
export const shouldOpen = (user: string) => open !== user && ((open = user), true);
export const panelPath = (id: string) => `/panels?id=${id}`;
