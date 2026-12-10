// El aparato empieza en Base y sube solo si lo demuestra. Mide únicamente mientras algo ya se está animando: medir no dibuja de más.
import '#lib/storage-moves'; // before reading the saved ceiling
import { MediaQuery } from 'svelte/reactivity';
import { Meter, ORDER, next, type Level } from './meter';
import { session } from './session.svelte';

const KEY = 'tonatiuh.ceiling'; // por aparato, no por cuenta: cada pantalla aguanta lo suyo
const readCeiling = (): Level => {
  try { const t = localStorage.getItem(KEY) as Level | null; return t && ORDER.includes(t) ? t : '3d'; } catch { return '3d'; }
};

class Levels {
  #still = new MediaQuery('prefers-reduced-motion: reduce');
  measured = $state<Level>('base');
  ceiling: Level = readCeiling();
  wall = $state(false);
  fixed = $derived(session.data?.preferences.level ?? 'auto');
  noMotion = $derived(this.#still.current || !!session.data?.preferences.reduceMotion);
  current = $derived<Level>(this.wall || this.noMotion ? 'base' : this.fixed === 'auto' ? this.measured : this.fixed);

  meter = new Meter();
  #until = 0;
  #previous = 0;
  #frame = 0;
  requests = 0; // cuadros pedidos: lo leen las pruebas de «quieto = cero»

  /** Avisa que algo se anima durante `ms`; se miden esos cuadros y nada más. */
  animating(ms: number) {
    if (this.fixed !== 'auto' || this.wall || this.noMotion || document.hidden) return;
    this.#until = Math.max(this.#until, performance.now() + ms);
    if (!this.#frame) { this.#previous = 0; this.#asks(); }
  }

  #asks() { this.requests++; this.#frame = requestAnimationFrame(this.#measures); }

  #measures = (t: number) => {
    this.#frame = 0;
    if (document.hidden) return;
    if (this.#previous) this.judge(this.meter.frame(t - this.#previous));
    this.#previous = t;
    if (t < this.#until) this.#asks();
  };

  judge(v: 'low' | 'up' | null) {
    if (!v || this.fixed !== 'auto') return;
    const fresh = next(this.measured, v, this.ceiling);
    if (v === 'low' && fresh !== this.measured) {
      this.ceiling = fresh; // lo que se trabó no se vuelve a intentar solo
      try { localStorage.setItem(KEY, fresh); } catch { /* sin almacenamiento: vale por esta carga */ }
    }
    this.measured = fresh;
  }

  /** El 3D no arrancó (sin WebGL o por software): este aparato se queda en Plus. */
  no3d() {
    this.ceiling = 'plus';
    if (this.measured === '3d') this.measured = 'plus';
  }

  forgetCeiling() {
    this.ceiling = '3d';
    this.measured = 'base';
    this.meter.restart();
    try { localStorage.removeItem(KEY); } catch { /* igual */ }
  }
}

export const level = new Levels();
