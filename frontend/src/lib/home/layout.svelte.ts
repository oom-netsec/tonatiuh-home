// The house geometry, with a session and in memory only: not on the public page and not stored on the device.
import { api, request } from '#lib/api/client';
import { setHome, EMPTY } from './iso';

const DEADLINE = 4000, RETRY = 8000;
class Home {
  /** Changes each time one arrives: whatever paints it remounts. */
  round = $state(0);
  #turn = 0;
  #t: ReturnType<typeof setTimeout> | undefined;
  /** One request at a time: two entries at once (the first session check and a wall key) share it, so neither drops the other's house. */
  #inProgress: Promise<void> | null = null;

  /** Before showing the inside. If slow or failing it holds nobody up: you get in without it and it arrives later. */
  async fetch(): Promise<void> {
    let late = false;
    let arrives = this.#inProgress;
    if (!arrives) {
      const is: Promise<void> = (arrives = this.#inProgress = this.#request(() => { if (late) this.round++; }).finally(() => { if (this.#inProgress === is) this.#inProgress = null; })); // after forget() a newer one may own the slot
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
  /** Again, now: after the geometry changes (importing a floor plan). Whatever paints it remounts on its own. */
  async renew(): Promise<void> { await this.#request(() => {}); }
  forget() { this.#inProgress = null; this.#turn++; clearTimeout(this.#t); setHome(EMPTY); }
}
export const homeLayout = new Home();
