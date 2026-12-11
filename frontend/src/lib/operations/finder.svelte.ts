import { find, LENGTH, EMPTY, type Options, type Result } from './search';
import type { Row } from './compare';

const DEADLINE = 600, PAUSE = 150; // ms

/** Searches in a separate thread, so thousands of lines don't freeze the page, and stops if an expression takes too long. While typing, it waits. */
export class Finder {
  result = $state.raw<Result>(EMPTY);
  searching = $state(false);
  #w: Worker | null = null;
  #n = 0;
  #deadline: ReturnType<typeof setTimeout> | undefined;
  #pause: ReturnType<typeof setTimeout> | undefined;
  #sent = false;

  constructor(private rows: Row[], private deadline = DEADLINE) {}

  search(q: string, or: Options) {
    const n = ++this.#n;
    clearTimeout(this.#deadline);
    clearTimeout(this.#pause);
    if (this.#running) this.#cut(); // the previous one was still running: no waiting
    if (!q || q.length > LENGTH) return this.#put(find(this.rows, q, or));
    this.searching = true;
    this.#pause = setTimeout(() => this.#send(n, q, or), PAUSE);
  }

  #running = false;
  #send(n: number, q: string, or: Options) {
    const no = () => this.#put(or.regex ? { ...EMPTY, error: 'bad' } : find(this.rows, q, or)); // no thread: plain text here; an expression, no
    try { this.#w ??= new Worker(new URL('./search.worker.ts', import.meta.url), { type: 'module' }); } catch { return no(); }
    const first = !this.#sent;
    this.#w.onmessage = (ev: MessageEvent<{ n: number; r: Result }>) => { if (ev.data.n === this.#n) { clearTimeout(this.#deadline); this.#put(ev.data.r); } };
    this.#w.onerror = () => { if (n === this.#n) { this.#cut(); no(); } };
    this.#w.postMessage({ ...(first ? { rows: this.rows } : {}), n, q, or });
    this.#sent = this.#running = true;
    this.#deadline = setTimeout(() => { if (n === this.#n) { this.#cut(); this.#put({ ...EMPTY, error: 'takes' }); } }, first ? this.deadline * 4 : this.deadline); // the first one also starts the thread
  }

  #put(r: Result) { this.searching = this.#running = false; this.result = r; }
  #cut() { this.#w?.terminate(); this.#w = null; this.#sent = this.#running = false; }
  release() { this.#n++; clearTimeout(this.#deadline); clearTimeout(this.#pause); this.#cut(); }
}
