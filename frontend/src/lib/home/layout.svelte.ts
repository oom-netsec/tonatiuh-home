// La geometría de la casa, con sesión y solo en memoria: no va en la página pública ni se guarda en el aparato.
import { api, request } from '#lib/api/client';
import { setHome, EMPTY } from './iso';

const DEADLINE = 4000, RETRY = 8000;
class Home {
  /** Cambia cada vez que llega una: lo que la pinta se vuelve a montar. */
  round = $state(0);
  #turn = 0;
  #t: ReturnType<typeof setTimeout> | undefined;
  /** One request at a time: two entries at once (the first session check and a wall key) share it, so neither drops the other's house. */
  #inProgress: Promise<void> | null = null;

  /** Antes de enseñar lo de adentro. Si tarda o falla no detiene a nadie: se entra sin ella y llega después. */
  async fetch(): Promise<void> {
    let late = false;
    let arrives = this.#inProgress;
    if (!arrives) {
      const is: Promise<void> = (arrives = this.#inProgress = this.#request(() => { if (late) this.round++; }).finally(() => { if (this.#inProgress === is) this.#inProgress = null; })); // after olvidar() a newer one may own the slot
    }
    await Promise.race([arrives, new Promise((ok) => setTimeout(ok, DEADLINE))]);
    late = true;
  }
  async #request(onArrive: () => void): Promise<void> {
    const mine = ++this.#turn;
    clearTimeout(this.#t);
    try {
      const m = await request(api.GET('/home/layout'));
      if (mine !== this.#turn) return;
      setHome(m);
      onArrive();
    } catch (f) {
      if (mine === this.#turn && (f as { state?: number }).state !== 401) this.#t = setTimeout(() => void this.#request(() => this.round++), RETRY);
    }
  }
  /** Otra vez, ya: tras cambiar la geometría (importar un plano). Quien la pinta se vuelve a montar por su cuenta. */
  async renew(): Promise<void> { await this.#request(() => {}); }
  forget() { this.#inProgress = null; this.#turn++; clearTimeout(this.#t); setHome(EMPTY); }
}
export const homeLayout = new Home();
