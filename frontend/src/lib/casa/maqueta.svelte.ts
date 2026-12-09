// La geometría de la casa, con sesión y solo en memoria: no va en la página pública ni se guarda en el aparato.
import { api, pedir } from '#lib/api/cliente';
import { ponerCasa, VACIA } from './iso';

const PLAZO = 4000, REINTENTO = 8000;
class LaCasa {
  /** Cambia cada vez que llega una: lo que la pinta se vuelve a montar. */
  vuelta = $state(0);
  #turno = 0;
  #t: ReturnType<typeof setTimeout> | undefined;
  /** One request at a time: two entries at once (the first session check and a wall key) share it, so neither drops the other's house. */
  #enCurso: Promise<void> | null = null;

  /** Antes de enseñar lo de adentro. Si tarda o falla no detiene a nadie: se entra sin ella y llega después. */
  async traer(): Promise<void> {
    let tarde = false;
    let llega = this.#enCurso;
    if (!llega) {
      const esta: Promise<void> = (llega = this.#enCurso = this.#pedir(() => { if (tarde) this.vuelta++; }).finally(() => { if (this.#enCurso === esta) this.#enCurso = null; })); // after olvidar() a newer one may own the slot
    }
    await Promise.race([llega, new Promise((ok) => setTimeout(ok, PLAZO))]);
    tarde = true;
  }
  async #pedir(alLlegar: () => void): Promise<void> {
    const mio = ++this.#turno;
    clearTimeout(this.#t);
    try {
      const m = await pedir(api.GET('/casa/maqueta'));
      if (mio !== this.#turno) return;
      ponerCasa(m);
      alLlegar();
    } catch (f) {
      if (mio === this.#turno && (f as { estado?: number }).estado !== 401) this.#t = setTimeout(() => void this.#pedir(() => this.vuelta++), REINTENTO);
    }
  }
  /** Otra vez, ya: tras cambiar la geometría (importar un plano). Quien la pinta se vuelve a montar por su cuenta. */
  async renovar(): Promise<void> { await this.#pedir(() => {}); }
  olvidar() { this.#enCurso = null; this.#turno++; clearTimeout(this.#t); ponerCasa(VACIA); }
}
export const laCasa = new LaCasa();
