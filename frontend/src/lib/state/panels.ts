import { api, request } from '#lib/api/client';
import { use } from './resource.svelte';

/** Los paneles de la cuenta. */
export const usePanels = () => use('panels', () => request(api.GET('/panels')), 'panel');
/** El que abre al entrar, una sola vez por cuenta y por carga. */
let open = '';
export const shouldOpen = (user: string) => open !== user && ((open = user), true);
export const panelPath = (id: string) => `/panels?id=${id}`;
