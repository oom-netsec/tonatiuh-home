// At 700 px or less tables become cards and their header is hidden (app.css): the order is picked with «Sort by».
import { MediaQuery } from 'svelte/reactivity';
export const tiles = new MediaQuery('max-width: 700px');
