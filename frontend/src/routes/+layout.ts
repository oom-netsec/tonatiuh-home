import { language } from '#lib/language/language.svelte';

export const ssr = false;
export const prerender = false;
/** The active language's texts, before anything is drawn. */
export const load = () => language.fetch('base');
