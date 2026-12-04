// Reglas puras para subir y bajar de nivel: sin navegador, para poder probarlas.
export type Nivel = 'base' | 'plus' | 'tresd';
export const ORDEN: Nivel[] = ['base', 'plus', 'tresd'];

const LENTO_MS = 34; // peor que 30 fps
const LENTOS_SEGUIDOS = 20;
const MUESTRA = 90;

export interface Cuenta { fps: number; p1: number; cuadros: number }

export function cuenta(ms: number[]): Cuenta {
  if (!ms.length) return { fps: 0, p1: 0, cuadros: 0 };
  const media = ms.reduce((a, b) => a + b, 0) / ms.length;
  const peor = [...ms].sort((a, b) => b - a)[Math.floor(ms.length / 100)]!;
  return { fps: 1000 / media, p1: 1000 / peor, cuadros: ms.length };
}

/** Recibe la duración de cada cuadro animado y dice si toca bajar, subir o nada. */
export class Medidor {
  #ms: number[] = [];
  #lentos = 0;

  cuadro(ms: number): 'baja' | 'sube' | null {
    if (ms > 1000) { this.#lentos = 0; return null; } // la pestaña estuvo dormida: no es un cuadro
    this.#lentos = ms > LENTO_MS ? this.#lentos + 1 : 0;
    if (this.#lentos >= LENTOS_SEGUIDOS) { this.reiniciar(); return 'baja'; }
    this.#ms.push(ms);
    if (this.#ms.length < MUESTRA) return null;
    const c = cuenta(this.#ms);
    this.#ms = [];
    return c.fps >= 55 && c.p1 >= 40 ? 'sube' : c.fps < 40 ? 'baja' : null;
  }

  reiniciar() { this.#ms = []; this.#lentos = 0; }
}

/** El nivel que toca: el fijado a mano manda; si no, uno a la vez y sin pasar del techo que ya se trabó. */
export function siguiente(actual: Nivel, veredicto: 'baja' | 'sube', techo: Nivel): Nivel {
  const i = ORDEN.indexOf(actual);
  return veredicto === 'baja' ? ORDEN[Math.max(0, i - 1)]! : ORDEN[Math.min(ORDEN.indexOf(techo), i + 1)]!;
}
