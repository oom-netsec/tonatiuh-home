/** How many videos at once: the rest wait their turn and start on their own when another stops.
 * One per video, not per camera: the same camera can show twice. It is per window; two windows add up. */
export class Turns {
  #row = $state.raw<symbol[]>([]);
  constructor(public limit: number) {}
  request(id: symbol) { if (!this.#row.includes(id)) this.#row = [...this.#row, id]; }
  release(id: symbol) { this.#row = this.#row.filter((x) => x !== id); }
  /** Its turn. */
  can(id: symbol) { const i = this.#row.indexOf(id); return i >= 0 && i < this.limit; }
  /** Asked and waiting. */
  wait(id: symbol) { return this.#row.indexOf(id) >= this.limit; }
}
