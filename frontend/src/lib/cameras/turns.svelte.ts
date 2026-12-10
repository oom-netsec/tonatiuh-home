/** Cuántos videos a la vez: los demás esperan su turno y entran solos cuando otro se apaga.
 * Uno por video, no por cámara: la misma puede salir dos veces. Es de esta ventana; dos ventanas suman. */
export class Turns {
  #row = $state.raw<symbol[]>([]);
  constructor(public limit: number) {}
  request(id: symbol) { if (!this.#row.includes(id)) this.#row = [...this.#row, id]; }
  release(id: symbol) { this.#row = this.#row.filter((x) => x !== id); }
  /** Le toca. */
  can(id: symbol) { const i = this.#row.indexOf(id); return i >= 0 && i < this.limit; }
  /** Lo pidió y espera. */
  wait(id: symbol) { return this.#row.indexOf(id) >= this.limit; }
}
