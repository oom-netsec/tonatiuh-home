// Una expresión puede tardar lo que quiera sin trabar la página: corre aparte y se corta (buscador.svelte.ts).
import { hallar, type Opciones } from './buscar';
import type { Fila } from './comparar';

let filas: Fila[] = [];
addEventListener('message', (ev: MessageEvent<{ filas?: Fila[]; n: number; q: string; o: Opciones }>) => {
  if (ev.data.filas) filas = ev.data.filas;
  postMessage({ n: ev.data.n, r: hallar(filas, ev.data.q, ev.data.o) });
});
