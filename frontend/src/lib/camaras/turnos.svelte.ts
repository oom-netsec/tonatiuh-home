/** Cuántos videos a la vez: los demás esperan su turno y entran solos cuando otro se apaga.
 * Uno por video, no por cámara: la misma puede salir dos veces. Es de esta ventana; dos ventanas suman. */
export class Turnos {
  #fila = $state.raw<symbol[]>([]);
  constructor(public tope: number) {}
  pedir(id: symbol) { if (!this.#fila.includes(id)) this.#fila = [...this.#fila, id]; }
  soltar(id: symbol) { this.#fila = this.#fila.filter((x) => x !== id); }
  /** Le toca. */
  puede(id: symbol) { const i = this.#fila.indexOf(id); return i >= 0 && i < this.tope; }
  /** Lo pidió y espera. */
  espera(id: symbol) { return this.#fila.indexOf(id) >= this.tope; }
}
