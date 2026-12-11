// The device starts at Base and moves up only if it proves it can. It measures only while something is already animating: measuring draws nothing extra.
import '#lib/storage-moves'; // before reading the saved ceiling
import { MediaQuery } from 'svelte/reactivity';
import { Meter, ORDER, next, type Level } from './meter';
import { session } from './session.svelte';

const KEY = 'tonatiuh.ceiling'; // per device, not per account: each screen handles what it can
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
  requests = 0; // frames requested: read by the «still = zero» tests

  /** Reports that something animates for `ms`; those frames are measured and nothing else. */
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
      this.ceiling = fresh; // what stuttered is not retried on its own
      try { localStorage.setItem(KEY, fresh); } catch { /* no storage: lasts for this page load */ }
    }
    this.measured = fresh;
  }

  /** 3D didn't start (no WebGL, or software only): this device stays on Plus. */
  no3d() {
    this.ceiling = 'plus';
    if (this.measured === '3d') this.measured = 'plus';
  }

  forgetCeiling() {
    this.ceiling = '3d';
    this.measured = 'base';
    this.meter.restart();
    try { localStorage.removeItem(KEY); } catch { /* same either way */ }
  }
}

export const level = new Levels();
