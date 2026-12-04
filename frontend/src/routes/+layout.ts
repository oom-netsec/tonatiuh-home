import { idioma } from '#lib/idioma/idioma.svelte';

export const ssr = false;
export const prerender = false;
/** Los textos del idioma activo, antes de pintar nada. */
export const load = () => idioma.traer('base');
