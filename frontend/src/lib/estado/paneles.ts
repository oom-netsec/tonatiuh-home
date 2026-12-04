import { api, pedir } from '#lib/api/cliente';
import { usar } from './recurso.svelte';

/** Los paneles de la cuenta. */
export const usarPaneles = () => usar('paneles', () => pedir(api.GET('/paneles')), 'panel');
/** El que abre al entrar, una sola vez por cuenta y por carga. */
let abierto = '';
export const tocaAbrir = (usuario: string) => abierto !== usuario && ((abierto = usuario), true);
export const rutaPanel = (id: string) => `/paneles?id=${id}`;
