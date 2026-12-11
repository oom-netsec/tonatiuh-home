import { tr } from '#lib/language/language.svelte';
import { Failure } from '#lib/api/client';

/** Cursor list: «load more» appends; never requests everything. */
export class Pages<T> {
  data = $state.raw<T[]>([]);
  next = $state<string | null>(null);
  loading = $state(false);
  ready = $state(false);
  error = $state('');
  #turn = 0;
  constructor(private read: (cursor: string | undefined) => Promise<{ data: T[]; next: string | null }>) {}
  #asks = async (cursor: string | undefined) => {
    const mine = ++this.#turn;
    this.loading = true;
    try {
      const r = await this.read(cursor);
      if (mine !== this.#turn) return;
      this.data = cursor ? [...this.data, ...r.data] : r.data;
      this.next = r.next;
      this.error = '';
      this.ready = true;
    } catch (f) { if (mine === this.#turn) this.error = f instanceof Failure ? f.message : tr('common.somethingWentWrong2'); } finally { if (mine === this.#turn) this.loading = false; }
  };
  begin = () => this.#asks(undefined);
  more = () => (this.next ? this.#asks(this.next) : Promise.resolve());
}
