import { language } from '#lib/language/language.svelte';

export const ssr = false;
export const prerender = false;
/** Los textos del idioma activo, antes de pintar nada. */
export const load = () => language.fetch('base');
