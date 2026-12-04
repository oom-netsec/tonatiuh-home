// A 700 px o menos las tablas son fichas y su encabezado se esconde (app.css): el orden se elige con «Ordenar por».
import { MediaQuery } from 'svelte/reactivity';
export const fichas = new MediaQuery('max-width: 700px');
