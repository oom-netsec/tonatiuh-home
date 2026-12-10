// Una expresión puede tardar lo que quiera sin trabar la página: corre aparte y se corta (buscador.svelte.ts).
import { find, type Options } from './search';
import type { Row } from './compare';

let rows: Row[] = [];
addEventListener('message', (ev: MessageEvent<{ rows?: Row[]; n: number; q: string; or: Options }>) => {
  if (ev.data.rows) rows = ev.data.rows;
  postMessage({ n: ev.data.n, r: find(rows, ev.data.q, ev.data.or) });
});
