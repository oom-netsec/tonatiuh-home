// El aparato empieza en Base y sube solo si lo demuestra. Mide únicamente mientras algo ya se está animando: medir no dibuja de más.
import { MediaQuery } from 'svelte/reactivity';
import { Medidor, ORDEN, siguiente, type Nivel } from './medidor';
import { sesion } from './sesion.svelte';

const CLAVE = 'tonatiuh.techo'; // por aparato, no por cuenta: cada pantalla aguanta lo suyo
const leerTecho = (): Nivel => {
  try { const t = localStorage.getItem(CLAVE) as Nivel | null; return t && ORDEN.includes(t) ? t : 'tresd'; } catch { return 'tresd'; }
};

class Niveles {
  #quieto = new MediaQuery('prefers-reduced-motion: reduce');
  medido = $state<Nivel>('base');
  techo: Nivel = leerTecho();
  pared = $state(false);
  fijo = $derived(sesion.datos?.preferencias.nivel ?? 'auto');
  sinMovimiento = $derived(this.#quieto.current || !!sesion.datos?.preferencias.reducirMovimiento);
  actual = $derived<Nivel>(this.pared || this.sinMovimiento ? 'base' : this.fijo === 'auto' ? this.medido : this.fijo);

  medidor = new Medidor();
  #hasta = 0;
  #previo = 0;
  #cuadro = 0;
  pedidos = 0; // cuadros pedidos: lo leen las pruebas de «quieto = cero»

  /** Avisa que algo se anima durante `ms`; se miden esos cuadros y nada más. */
  animando(ms: number) {
    if (this.fijo !== 'auto' || this.pared || this.sinMovimiento || document.hidden) return;
    this.#hasta = Math.max(this.#hasta, performance.now() + ms);
    if (!this.#cuadro) { this.#previo = 0; this.#pide(); }
  }

  #pide() { this.pedidos++; this.#cuadro = requestAnimationFrame(this.#mide); }

  #mide = (t: number) => {
    this.#cuadro = 0;
    if (document.hidden) return;
    if (this.#previo) this.juzgar(this.medidor.cuadro(t - this.#previo));
    this.#previo = t;
    if (t < this.#hasta) this.#pide();
  };

  juzgar(v: 'baja' | 'sube' | null) {
    if (!v || this.fijo !== 'auto') return;
    const nuevo = siguiente(this.medido, v, this.techo);
    if (v === 'baja' && nuevo !== this.medido) {
      this.techo = nuevo; // lo que se trabó no se vuelve a intentar solo
      try { localStorage.setItem(CLAVE, nuevo); } catch { /* sin almacenamiento: vale por esta carga */ }
    }
    this.medido = nuevo;
  }

  /** El 3D no arrancó (sin WebGL o por software): este aparato se queda en Plus. */
  sinTresd() {
    this.techo = 'plus';
    if (this.medido === 'tresd') this.medido = 'plus';
  }

  olvidarTecho() {
    this.techo = 'tresd';
    this.medido = 'base';
    this.medidor.reiniciar();
    try { localStorage.removeItem(CLAVE); } catch { /* igual */ }
  }
}

export const nivel = new Niveles();
