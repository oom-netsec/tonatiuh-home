// La coreografía de entrada, para todas las páginas. Nadie anima a mano: al navegar se abre una ventana corta en la que lo que aparece
// en la página llega en cascada (piezas), lo que mide crece (data-crece), las gráficas se trazan (data-traza) y las cifras ruedan.
// Cerrada la ventana no queda nada escuchando: un dato vivo no reanima la página. Base: solo transform, opacity y clip-path;
// el desenfoque es de Plus y 3D. Sin dibujar por su cuenta: todo es WAAPI, y al terminar no queda ni una animación.
import { level } from '#lib/state/level.svelte';
import { LEAVE_MS, STEP, WEIGHT, PIECE, CURTAIN, STROKE, LAST, ALREADY_SEEN } from './timings';

const INTEGER = '.svelte-flow, .scene'; // el editor y la casa tienen lo suyo: solo aparecen
const FOREIGN = '.svelte-flow *, .scene *, .number, .viewer-only, dialog, video, svg *, [data-still]';
const MAX = 36, FIGURES_MAX = 60, LIMIT = 4000;
const BASE = { pieces: 12, figures: 14 }; // medido: con más capas, un aparato sin GPU baja de 48 a 28 fps al cambiar de página

/** Parte un bloque en lo que se ve llegar: baja mientras sea grande y tenga hijos; una lista o tabla, por renglones. */
export function pieces(root: Element, height: number, until = MAX, thick = false, cut = 0.28): HTMLElement[] {
  const r: HTMLElement[] = [];
  const view = (e: Element) => {
    if (r.length >= until || !(e instanceof HTMLElement) || e.matches(FOREIGN)) return;
    const b = e.getBoundingClientRect();
    if (!b.width || b.top > height || b.bottom < 0) {
      // con display: contents la caja es cero y los hijos sí se ven
      if (!b.width && getComputedStyle(e).display === 'contents') for (const h of e.children) view(h);
      return;
    }
    if (e.matches(INTEGER)) { r.push(e); return; }
    const children = [...e.children].filter((h) => !(h instanceof HTMLElement && h.matches('.viewer-only')));
    const list = !thick && /^(UL|OL|TBODY|TABLE|DL)$/.test(e.tagName) && children.length > 1;
    if (e.querySelector('h1, .views') || list || (children.length > 0 && b.height > height * cut && !/^(FIGURE|TR|LI|BUTTON|A|P|LABEL)$/.test(e.tagName))) { for (const h of children) view(h); return; }
    if (e.tagName !== 'H1') r.push(e);
  };
  view(root);
  return r;
}

class Choreography {
  /** La ventana está abierta (o por abrirse): lo lee quien nace dentro de ella, como el título. */
  isOpen = true;
  cuts = false;
  #views = new Set<string>();
  #root: HTMLElement | null = null;
  #eye: MutationObserver | null = null;
  #closes: ReturnType<typeof setTimeout> | undefined;
  #done = new WeakSet<Element>();
  #start = 0;

  /** Antes de que exista la página nueva. */
  prepare(path: string) {
    this.close();
    this.isOpen = !level.noMotion;
    this.cuts = this.#views.has(path);
    this.#views.add(path);
  }

  /** La página ya está: llega lo que hay y, mientras dure la ventana, lo que vaya llegando. */
  open(root: HTMLElement | undefined) {
    if (!root || level.noMotion) { this.close(); return; }
    this.#eye?.disconnect();
    this.isOpen = true;
    this.#root = root;
    this.#done = new WeakSet();
    this.#start = performance.now();
    this.#arrive([...root.children]);
    this.#eye = new MutationObserver((ms) => this.#arrive(ms.flatMap((m) => [...m.addedNodes]).filter((n): n is Element => n instanceof Element && n.isConnected)));
    this.#eye.observe(root, { childList: true, subtree: true });
    this.#wait();
  }

  close() {
    this.isOpen = false;
    clearTimeout(this.#closes);
    this.#eye?.disconnect();
    this.#eye = null;
    this.#root = null;
  }

  #wait() {
    clearTimeout(this.#closes);
    this.#closes = setTimeout(() => {
      if (performance.now() - this.#start < LIMIT && this.#root?.querySelector('[aria-busy=true]')) this.#wait(); // falta algo por llegar
      else this.close();
    }, 800);
  }

  #already(e: Element) { for (let x: Element | null = e; x && x !== this.#root; x = x.parentElement) if (this.#done.has(x)) return true; return false; }

  #arrive(fresh: Element[]) {
    if (!fresh.length) return;
    const k = this.cuts ? ALREADY_SEEN : 1, height = innerHeight, soft = level.current !== 'base', leave = soft ? LEAVE_MS : 0; // con lo viejo todavía yéndose, lo nuevo espera un instante
    const l: HTMLElement[] = [], max = soft ? MAX : BASE.pieces, figures = soft ? FIGURES_MAX : BASE.figures;
    const arrive = fresh.filter((n) => !n.closest(FOREIGN) && !this.#already(n));
    for (const cut of soft ? [0.28] : [0.5, 0.28, 0.14]) { // Base: bloques grandes; si salen pocos, más finos
      l.length = 0;
      for (const n of arrive) if (l.length < max) l.push(...pieces(n, height, max - l.length, !soft, cut));
      if (l.length >= 6) break;
    }
    const away = new Map(l.map((e) => [e, e.getBoundingClientRect()] as const));
    l.sort((a, b) => away.get(a)!.top + away.get(a)!.left * 0.35 - away.get(b)!.top - away.get(b)!.left * 0.35); // en diagonal, como se lee
    const arrives = (i: number) => (leave + Math.min(i * STEP, LAST - leave)) * k;
    l.forEach((e, i) => {
      this.#done.add(e);
      const own = e.matches(INTEGER) || getComputedStyle(e).transform !== 'none', blur = soft && i < 18 && !e.matches(INTEGER);
      e.animate([{ opacity: 0, ...(own ? {} : { transform: 'translateY(16px)' }), ...(blur ? { filter: 'blur(7px)' } : {}) }, { opacity: 1, ...(own ? {} : { transform: 'none' }), ...(blur ? { filter: 'blur(0)' } : {}) }], { duration: PIECE * k, delay: arrives(i), easing: WEIGHT, fill: 'backwards' });
    });
    // lo que mide, se traza o rueda: con su lectura de verdad, desde cero hasta ella
    const inside = (sel: string) => fresh.flatMap((n) => [...(n.matches(sel) ? [n] : []), ...n.querySelectorAll(sel)]).filter((e): e is HTMLElement => e instanceof HTMLElement || e instanceof SVGElement).filter((e) => { if (this.#done.has(e)) return false; const b = e.getBoundingClientRect(); return b.top < height && b.bottom >= 0; });
    // offset 0: un solo cuadro sin él sería el final, no el principio
    const t = { duration: (STROKE - 60) * k, easing: WEIGHT, fill: 'backwards' as const };
    inside('[data-grows]').slice(0, figures * 2).forEach((e, i) => { this.#done.add(e); e.animate([{ transform: { x: 'scaleX(0)', y: 'scaleY(0)', halo: 'scale(0.55)', turns: 'rotate(-150deg)' }[e.dataset.grows!] ?? 'none', offset: 0 }], { ...t, delay: Math.min(i * 14, 110) * k }); });
    inside('[data-traces]').slice(0, soft ? 8 : 2).forEach((e) => { this.#done.add(e); e.animate([{ transform: 'translateX(-101%)', offset: 0 }], t); e.firstElementChild?.animate([{ transform: 'translateX(101%)', offset: 0 }], t); });
    inside('.strip').slice(0, figures).forEach((e, i) => { this.#done.add(e); e.animate([{ transform: 'translateY(0)', offset: 0 }], { ...t, delay: Math.min(i * 16, 110) * k }); });
    if (l.length) level.animating(PIECE + LAST);
  }
}

export const choreography = new Choreography();

/** Lo que dure, y un poco: una animación que nunca avisa no deja nada a medias. */
const until = (a: Animation, ms: number) => Promise.race([a.finished.catch(() => {}), new Promise((r) => setTimeout(r, ms + 150))]);

/** La pantalla se abre en círculo desde donde está el sol, que está a media pantalla y no a media página. En Base el recorte repintaría la pantalla entera en cada cuadro: ahí el sol se desvanece. */
export function curtain(shell: HTMLElement): Promise<unknown> {
  if (level.noMotion) return Promise.resolve();
  level.animating(CURTAIN);
  if (level.current === 'base') return until((document.querySelector('.entrance') ?? shell).animate([{ opacity: 1 }, { opacity: 0 }], { duration: 260, easing: 'ease-in', fill: 'forwards' }), 260);
  const sun = document.querySelector('.entrance .sun')?.getBoundingClientRect(), c = shell.getBoundingClientRect();
  const x = sun ? sun.left + sun.width / 2 : innerWidth / 2, y = sun ? sun.top + sun.height / 2 : innerHeight / 2;
  const r = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)) + 8, en = `${(x - c.left).toFixed(1)}px ${(y - c.top).toFixed(1)}px`;
  return until(shell.animate([{ clipPath: `circle(0px at ${en})` }, { clipPath: `circle(${r.toFixed(1)}px at ${en})` }], { duration: CURTAIN, easing: 'cubic-bezier(0.5, 0, 0.2, 1)' }), CURTAIN);
}

/** Un dato real cambió: la pieza lo acusa una vez. */
export function pulse(el: Element | null | undefined) {
  if (!el || level.noMotion || document.hidden) return;
  el.animate([{ transform: 'scale(1)' }, { transform: 'scale(1.9)', opacity: 0.55, offset: 0.3 }, { transform: 'scale(1)', opacity: 1 }], { duration: 700, easing: WEIGHT });
}

/** Entre una página y otra, una mancha de luz cruza el fondo una vez (Plus y 3D). */
export const flash = (el: HTMLElement | undefined) => void el?.animate([{ opacity: 0, transform: 'translate(-12%, -6%) scale(0.9)' }, { opacity: 0.55, offset: 0.35 }, { opacity: 0, transform: 'translate(8%, 4%) scale(1.1)' }], { duration: 640, easing: 'ease-out' });
