// Reglas puras para subir y bajar de nivel: sin navegador, para poder probarlas.
export type Level = 'base' | 'plus' | '3d';
export const ORDER: Level[] = ['base', 'plus', '3d'];

const SLOW_MS = 34; // peor que 30 fps
const CONSECUTIVE_SLOW = 20;
const SHOWS = 90;

export interface Account { fps: number; p1: number; frames: number }

export function account(ms: number[]): Account {
  if (!ms.length) return { fps: 0, p1: 0, frames: 0 };
  const medium = ms.reduce((a, b) => a + b, 0) / ms.length;
  const worst = [...ms].sort((a, b) => b - a)[Math.floor(ms.length / 100)]!;
  return { fps: 1000 / medium, p1: 1000 / worst, frames: ms.length };
}

/** Recibe la duración de cada cuadro animado y dice si toca bajar, subir o nada. */
export class Meter {
  #ms: number[] = [];
  #slow = 0;

  frame(ms: number): 'low' | 'up' | null {
    if (ms > 1000) { this.#slow = 0; return null; } // la pestaña estuvo dormida: no es un cuadro
    this.#slow = ms > SLOW_MS ? this.#slow + 1 : 0;
    if (this.#slow >= CONSECUTIVE_SLOW) { this.restart(); return 'low'; }
    this.#ms.push(ms);
    if (this.#ms.length < SHOWS) return null;
    const c = account(this.#ms);
    this.#ms = [];
    return c.fps >= 55 && c.p1 >= 40 ? 'up' : c.fps < 40 ? 'low' : null;
  }

  restart() { this.#ms = []; this.#slow = 0; }
}

/** El nivel que toca: el fijado a mano manda; si no, uno a la vez y sin pasar del techo que ya se trabó. */
export function next(current: Level, verdict: 'low' | 'up', ceiling: Level): Level {
  const i = ORDER.indexOf(current);
  return verdict === 'low' ? ORDER[Math.max(0, i - 1)]! : ORDER[Math.min(ORDER.indexOf(ceiling), i + 1)]!;
}
