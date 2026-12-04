// La coreografía de entrada, para todas las páginas. Nadie anima a mano: al navegar se abre una ventana corta en la que lo que aparece
// en la página llega en cascada (piezas), lo que mide crece (data-crece), las gráficas se trazan (data-traza) y las cifras ruedan.
// Cerrada la ventana no queda nada escuchando: un dato vivo no reanima la página. Base: solo transform, opacity y clip-path;
// el desenfoque es de Plus y 3D. Sin dibujar por su cuenta: todo es WAAPI, y al terminar no queda ni una animación.
import { nivel } from '#lib/estado/nivel.svelte';
import { DEJA, PASO, PESO, PIEZA, TELON, TRAZO, ULTIMA, YA_VISTA } from './tiempos';

const ENTERO = '.svelte-flow, .escena'; // el editor y la casa tienen lo suyo: solo aparecen
const AJENO = '.svelte-flow *, .escena *, .numero, .solo-lector, dialog, video, svg *, [data-quieta]';
const MAX = 36, MAX_CIFRAS = 60, TOPE = 4000;
const BASE = { piezas: 12, cifras: 14 }; // medido: con más capas, un aparato sin GPU baja de 48 a 28 fps al cambiar de página

/** Parte un bloque en lo que se ve llegar: baja mientras sea grande y tenga hijos; una lista o tabla, por renglones. */
export function piezas(raiz: Element, alto: number, hasta = MAX, gruesas = false, corte = 0.28): HTMLElement[] {
  const r: HTMLElement[] = [];
  const ver = (e: Element) => {
    if (r.length >= hasta || !(e instanceof HTMLElement) || e.matches(AJENO)) return;
    const b = e.getBoundingClientRect();
    if (!b.width || b.top > alto || b.bottom < 0) {
      // con display: contents la caja es cero y los hijos sí se ven
      if (!b.width && getComputedStyle(e).display === 'contents') for (const h of e.children) ver(h);
      return;
    }
    if (e.matches(ENTERO)) { r.push(e); return; }
    const hijos = [...e.children].filter((h) => !(h instanceof HTMLElement && h.matches('.solo-lector')));
    const lista = !gruesas && /^(UL|OL|TBODY|TABLE|DL)$/.test(e.tagName) && hijos.length > 1;
    if (e.querySelector('h1, .vistas') || lista || (hijos.length > 0 && b.height > alto * corte && !/^(FIGURE|TR|LI|BUTTON|A|P|LABEL)$/.test(e.tagName))) { for (const h of hijos) ver(h); return; }
    if (e.tagName !== 'H1') r.push(e);
  };
  ver(raiz);
  return r;
}

class Coreografia {
  /** La ventana está abierta (o por abrirse): lo lee quien nace dentro de ella, como el título. */
  abierta = true;
  corta = false;
  #vistas = new Set<string>();
  #raiz: HTMLElement | null = null;
  #ojo: MutationObserver | null = null;
  #cierra: ReturnType<typeof setTimeout> | undefined;
  #hechas = new WeakSet<Element>();
  #inicio = 0;

  /** Antes de que exista la página nueva. */
  preparar(ruta: string) {
    this.cerrar();
    this.abierta = !nivel.sinMovimiento;
    this.corta = this.#vistas.has(ruta);
    this.#vistas.add(ruta);
  }

  /** La página ya está: llega lo que hay y, mientras dure la ventana, lo que vaya llegando. */
  abrir(raiz: HTMLElement | undefined) {
    if (!raiz || nivel.sinMovimiento) { this.cerrar(); return; }
    this.#ojo?.disconnect();
    this.abierta = true;
    this.#raiz = raiz;
    this.#hechas = new WeakSet();
    this.#inicio = performance.now();
    this.#llegar([...raiz.children]);
    this.#ojo = new MutationObserver((ms) => this.#llegar(ms.flatMap((m) => [...m.addedNodes]).filter((n): n is Element => n instanceof Element && n.isConnected)));
    this.#ojo.observe(raiz, { childList: true, subtree: true });
    this.#espera();
  }

  cerrar() {
    this.abierta = false;
    clearTimeout(this.#cierra);
    this.#ojo?.disconnect();
    this.#ojo = null;
    this.#raiz = null;
  }

  #espera() {
    clearTimeout(this.#cierra);
    this.#cierra = setTimeout(() => {
      if (performance.now() - this.#inicio < TOPE && this.#raiz?.querySelector('[aria-busy=true]')) this.#espera(); // falta algo por llegar
      else this.cerrar();
    }, 800);
  }

  #ya(e: Element) { for (let x: Element | null = e; x && x !== this.#raiz; x = x.parentElement) if (this.#hechas.has(x)) return true; return false; }

  #llegar(nuevos: Element[]) {
    if (!nuevos.length) return;
    const k = this.corta ? YA_VISTA : 1, alto = innerHeight, suaves = nivel.actual !== 'base', deja = suaves ? DEJA : 0; // con lo viejo todavía yéndose, lo nuevo espera un instante
    const l: HTMLElement[] = [], max = suaves ? MAX : BASE.piezas, cifras = suaves ? MAX_CIFRAS : BASE.cifras;
    const llegan = nuevos.filter((n) => !n.closest(AJENO) && !this.#ya(n));
    for (const corte of suaves ? [0.28] : [0.5, 0.28, 0.14]) { // Base: bloques grandes; si salen pocos, más finos
      l.length = 0;
      for (const n of llegan) if (l.length < max) l.push(...piezas(n, alto, max - l.length, !suaves, corte));
      if (l.length >= 6) break;
    }
    const fuera = new Map(l.map((e) => [e, e.getBoundingClientRect()] as const));
    l.sort((a, b) => fuera.get(a)!.top + fuera.get(a)!.left * 0.35 - fuera.get(b)!.top - fuera.get(b)!.left * 0.35); // en diagonal, como se lee
    const llega = (i: number) => (deja + Math.min(i * PASO, ULTIMA - deja)) * k;
    l.forEach((e, i) => {
      this.#hechas.add(e);
      const propio = e.matches(ENTERO) || getComputedStyle(e).transform !== 'none', blur = suaves && i < 18 && !e.matches(ENTERO);
      e.animate([{ opacity: 0, ...(propio ? {} : { transform: 'translateY(16px)' }), ...(blur ? { filter: 'blur(7px)' } : {}) }, { opacity: 1, ...(propio ? {} : { transform: 'none' }), ...(blur ? { filter: 'blur(0)' } : {}) }], { duration: PIEZA * k, delay: llega(i), easing: PESO, fill: 'backwards' });
    });
    // lo que mide, se traza o rueda: con su lectura de verdad, desde cero hasta ella
    const dentro = (sel: string) => nuevos.flatMap((n) => [...(n.matches(sel) ? [n] : []), ...n.querySelectorAll(sel)]).filter((e): e is HTMLElement => e instanceof HTMLElement || e instanceof SVGElement).filter((e) => { if (this.#hechas.has(e)) return false; const b = e.getBoundingClientRect(); return b.top < alto && b.bottom >= 0; });
    // offset 0: un solo cuadro sin él sería el final, no el principio
    const t = { duration: (TRAZO - 60) * k, easing: PESO, fill: 'backwards' as const };
    dentro('[data-crece]').slice(0, cifras * 2).forEach((e, i) => { this.#hechas.add(e); e.animate([{ transform: { x: 'scaleX(0)', y: 'scaleY(0)', halo: 'scale(0.55)', gira: 'rotate(-150deg)' }[e.dataset.crece!] ?? 'none', offset: 0 }], { ...t, delay: Math.min(i * 14, 110) * k }); });
    dentro('[data-traza]').slice(0, suaves ? 8 : 2).forEach((e) => { this.#hechas.add(e); e.animate([{ transform: 'translateX(-101%)', offset: 0 }], t); e.firstElementChild?.animate([{ transform: 'translateX(101%)', offset: 0 }], t); });
    dentro('.tira').slice(0, cifras).forEach((e, i) => { this.#hechas.add(e); e.animate([{ transform: 'translateY(0)', offset: 0 }], { ...t, delay: Math.min(i * 16, 110) * k }); });
    if (l.length) nivel.animando(PIEZA + ULTIMA);
  }
}

export const coreografia = new Coreografia();

/** Lo que dure, y un poco: una animación que nunca avisa no deja nada a medias. */
const hasta = (a: Animation, ms: number) => Promise.race([a.finished.catch(() => {}), new Promise((r) => setTimeout(r, ms + 150))]);

/** La pantalla se abre en círculo desde donde está el sol, que está a media pantalla y no a media página. En Base el recorte repintaría la pantalla entera en cada cuadro: ahí el sol se desvanece. */
export function telon(casco: HTMLElement): Promise<unknown> {
  if (nivel.sinMovimiento) return Promise.resolve();
  nivel.animando(TELON);
  if (nivel.actual === 'base') return hasta((document.querySelector('.entrada') ?? casco).animate([{ opacity: 1 }, { opacity: 0 }], { duration: 260, easing: 'ease-in', fill: 'forwards' }), 260);
  const sol = document.querySelector('.entrada .sol')?.getBoundingClientRect(), c = casco.getBoundingClientRect();
  const x = sol ? sol.left + sol.width / 2 : innerWidth / 2, y = sol ? sol.top + sol.height / 2 : innerHeight / 2;
  const r = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)) + 8, en = `${(x - c.left).toFixed(1)}px ${(y - c.top).toFixed(1)}px`;
  return hasta(casco.animate([{ clipPath: `circle(0px at ${en})` }, { clipPath: `circle(${r.toFixed(1)}px at ${en})` }], { duration: TELON, easing: 'cubic-bezier(0.5, 0, 0.2, 1)' }), TELON);
}

/** Un dato real cambió: la pieza lo acusa una vez. */
export function pulso(el: Element | null | undefined) {
  if (!el || nivel.sinMovimiento || document.hidden) return;
  el.animate([{ transform: 'scale(1)' }, { transform: 'scale(1.9)', opacity: 0.55, offset: 0.3 }, { transform: 'scale(1)', opacity: 1 }], { duration: 700, easing: PESO });
}

/** Entre una página y otra, una mancha de luz cruza el fondo una vez (Plus y 3D). */
export const destello = (el: HTMLElement | undefined) => void el?.animate([{ opacity: 0, transform: 'translate(-12%, -6%) scale(0.9)' }, { opacity: 0.55, offset: 0.35 }, { opacity: 0, transform: 'translate(8%, 4%) scale(1.1)' }], { duration: 640, easing: 'ease-out' });
