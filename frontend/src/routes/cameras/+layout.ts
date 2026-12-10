import { language } from '#lib/language/language.svelte';

export const load = () => language.fetch('rest');
