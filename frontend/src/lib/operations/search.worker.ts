// An expression can take as long as it likes without freezing the page: it runs apart and gets cut off (finder.svelte.ts).
import { find, type Options } from './search';
import type { Row } from './compare';

let rows: Row[] = [];
addEventListener('message', (ev: MessageEvent<{ rows?: Row[]; n: number; q: string; or: Options }>) => {
  if (ev.data.rows) rows = ev.data.rows;
  postMessage({ n: ev.data.n, r: find(rows, ev.data.q, ev.data.or) });
});
