// The entry choreography, for every page. Nobody animates by hand: on navigation a short window opens in which whatever appears
// on the page cascades in (pieces), what measures grows (data-grows), charts are traced (data-traces) and numbers roll.
// Once the window closes nothing keeps listening: live data doesn't reanimate the page. Base: only transform, opacity and clip-path;
// blur is for Plus and 3D. No drawing of its own: it is all WAAPI, and when done not a single animation remains.
import { level } from '#lib/state/level.svelte';
import { LEAVE_MS, STEP, WEIGHT, PIECE, CURTAIN, STROKE, LAST, ALREADY_SEEN } from './timings';

const INTEGER = '.svelte-flow, .scene'; // the editor and the house have their own: they only appear
const FOREIGN = '.svelte-flow *, .scene *, .number, .viewer-only, dialog, video, svg *, [data-still]';
const MAX = 36, FIGURES_MAX = 60, LIMIT = 4000;
const BASE = { pieces: 12, figures: 14 }; // measured: with more layers, a device without a GPU drops from 48 to 28 fps on page change

/** Splits a block into what is seen arriving: descends while it is large and has children; a list or table, by rows. */
export function pieces(root: Element, height: number, until = MAX, thick = false, cut = 0.28): HTMLElement[] {
  const r: HTMLElement[] = [];
  const view = (e: Element) => {
    if (r.length >= until || !(e instanceof HTMLElement) || e.matches(FOREIGN)) return;
    const b = e.getBoundingClientRect();
    if (!b.width || b.top > height || b.bottom < 0) {
      // with display: contents the box is zero and the children do show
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
  /** The window is open (or about to be): read by whatever is born inside it, like the title. */
  isOpen = true;
  cuts = false;
  #views = new Set<string>();
  #root: HTMLElement | null = null;
  #eye: MutationObserver | null = null;
  #closes: ReturnType<typeof setTimeout> | undefined;
  #done = new WeakSet<Element>();
  #start = 0;

  /** Before the new page exists. */
  prepare(path: string) {
    this.close();
    this.isOpen = !level.noMotion;
    this.cuts = this.#views.has(path);
    this.#views.add(path);
  }

  /** The page is there: what exists arrives and, while the window lasts, whatever keeps arriving. */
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
      if (performance.now() - this.#start < LIMIT && this.#root?.querySelector('[aria-busy=true]')) this.#wait(); // something is still to arrive
      else this.close();
    }, 800);
  }

  #already(e: Element) { for (let x: Element | null = e; x && x !== this.#root; x = x.parentElement) if (this.#done.has(x)) return true; return false; }

  #arrive(fresh: Element[]) {
    if (!fresh.length) return;
    const k = this.cuts ? ALREADY_SEEN : 1, height = innerHeight, soft = level.current !== 'base', leave = soft ? LEAVE_MS : 0; // with the old still leaving, the new waits a moment
    const l: HTMLElement[] = [], max = soft ? MAX : BASE.pieces, figures = soft ? FIGURES_MAX : BASE.figures;
    const arrive = fresh.filter((n) => !n.closest(FOREIGN) && !this.#already(n));
    for (const cut of soft ? [0.28] : [0.5, 0.28, 0.14]) { // Base: large blocks; if too few come out, finer ones
      l.length = 0;
      for (const n of arrive) if (l.length < max) l.push(...pieces(n, height, max - l.length, !soft, cut));
      if (l.length >= 6) break;
    }
    const away = new Map(l.map((e) => [e, e.getBoundingClientRect()] as const));
    l.sort((a, b) => away.get(a)!.top + away.get(a)!.left * 0.35 - away.get(b)!.top - away.get(b)!.left * 0.35); // diagonally, the way people read
    const arrives = (i: number) => (leave + Math.min(i * STEP, LAST - leave)) * k;
    l.forEach((e, i) => {
      this.#done.add(e);
      const own = e.matches(INTEGER) || getComputedStyle(e).transform !== 'none', blur = soft && i < 18 && !e.matches(INTEGER);
      e.animate([{ opacity: 0, ...(own ? {} : { transform: 'translateY(16px)' }), ...(blur ? { filter: 'blur(7px)' } : {}) }, { opacity: 1, ...(own ? {} : { transform: 'none' }), ...(blur ? { filter: 'blur(0)' } : {}) }], { duration: PIECE * k, delay: arrives(i), easing: WEIGHT, fill: 'backwards' });
    });
    // what measures, traces or rolls: with its real reading, from zero up to it
    const inside = (sel: string) => fresh.flatMap((n) => [...(n.matches(sel) ? [n] : []), ...n.querySelectorAll(sel)]).filter((e): e is HTMLElement => e instanceof HTMLElement || e instanceof SVGElement).filter((e) => { if (this.#done.has(e)) return false; const b = e.getBoundingClientRect(); return b.top < height && b.bottom >= 0; });
    // offset 0: a single keyframe without it would be the end, not the start
    const t = { duration: (STROKE - 60) * k, easing: WEIGHT, fill: 'backwards' as const };
    inside('[data-grows]').slice(0, figures * 2).forEach((e, i) => { this.#done.add(e); e.animate([{ transform: { x: 'scaleX(0)', y: 'scaleY(0)', halo: 'scale(0.55)', turns: 'rotate(-150deg)' }[e.dataset.grows!] ?? 'none', offset: 0 }], { ...t, delay: Math.min(i * 14, 110) * k }); });
    inside('[data-traces]').slice(0, soft ? 8 : 2).forEach((e) => { this.#done.add(e); e.animate([{ transform: 'translateX(-101%)', offset: 0 }], t); e.firstElementChild?.animate([{ transform: 'translateX(101%)', offset: 0 }], t); });
    inside('.strip').slice(0, figures).forEach((e, i) => { this.#done.add(e); e.animate([{ transform: 'translateY(0)', offset: 0 }], { ...t, delay: Math.min(i * 16, 110) * k }); });
    if (l.length) level.animating(PIECE + LAST);
  }
}

export const choreography = new Choreography();

/** Its duration, plus a little: an animation that never reports leaves nothing half done. */
const until = (a: Animation, ms: number) => Promise.race([a.finished.catch(() => {}), new Promise((r) => setTimeout(r, ms + 150))]);

/** The screen opens in a circle from where the sun is, mid-screen rather than mid-page. On Base the clip would repaint the whole screen every frame: there the sun fades instead. */
export function curtain(shell: HTMLElement): Promise<unknown> {
  if (level.noMotion) return Promise.resolve();
  level.animating(CURTAIN);
  if (level.current === 'base') return until((document.querySelector('.entrance') ?? shell).animate([{ opacity: 1 }, { opacity: 0 }], { duration: 260, easing: 'ease-in', fill: 'forwards' }), 260);
  const sun = document.querySelector('.entrance .sun')?.getBoundingClientRect(), c = shell.getBoundingClientRect();
  const x = sun ? sun.left + sun.width / 2 : innerWidth / 2, y = sun ? sun.top + sun.height / 2 : innerHeight / 2;
  const r = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)) + 8, en = `${(x - c.left).toFixed(1)}px ${(y - c.top).toFixed(1)}px`;
  return until(shell.animate([{ clipPath: `circle(0px at ${en})` }, { clipPath: `circle(${r.toFixed(1)}px at ${en})` }], { duration: CURTAIN, easing: 'cubic-bezier(0.5, 0, 0.2, 1)' }), CURTAIN);
}

/** Real data changed: the piece acknowledges it once. */
export function pulse(el: Element | null | undefined) {
  if (!el || level.noMotion || document.hidden) return;
  el.animate([{ transform: 'scale(1)' }, { transform: 'scale(1.9)', opacity: 0.55, offset: 0.3 }, { transform: 'scale(1)', opacity: 1 }], { duration: 700, easing: WEIGHT });
}

/** Between pages, a patch of light crosses the background once (Plus and 3D). */
export const flash = (el: HTMLElement | undefined) => void el?.animate([{ opacity: 0, transform: 'translate(-12%, -6%) scale(0.9)' }, { opacity: 0.55, offset: 0.35 }, { opacity: 0, transform: 'translate(8%, 4%) scale(1.1)' }], { duration: 640, easing: 'ease-out' });

/** The old page leaves as an inert copy over the new one, which is live and takes every touch from the first moment.
 *  Not a view transition: while one captures, Chromium sends clicks to <html>. */
export function leave(el: HTMLElement | undefined) {
  if (!el) return;
  const frame = document.createElement('div');
  // Nothing here may stop the navigation: on any failure there is simply no copy.
  try { copies(el, frame); } catch { frame.remove(); }
}

function copies(el: HTMLElement, frame: HTMLElement) {
  const r = el.getBoundingClientRect(), copy = document.createElement('div');
  frame.className = 'leaving';
  frame.inert = true;
  frame.setAttribute('aria-hidden', 'true');
  copy.append(...[...el.childNodes].map((n) => n.cloneNode(true)));
  // Out of the page's radio groups before it goes in: a checked copy would uncheck the original. It stays checked.
  for (const x of copy.querySelectorAll('input[type=radio][name]')) x.removeAttribute('name');
  // A clone keeps what was typed and ticked, but not a select's choice, what a canvas drew or a video's frame.
  const pairs = <T extends Element>(sel: string) => { const b = copy.querySelectorAll<T>(sel); return [...el.querySelectorAll<T>(sel)].map((o, i) => [o, b[i]!] as const); };
  for (const [o, c] of pairs<HTMLSelectElement>('select')) for (const [i, x] of [...o.options].entries()) c.options[i]!.selected = x.selected;
  // A WebGL canvas keeps its drawing only within the task that rendered it: `repaint` asks its owner to render now (home/scene.ts).
  // One that can't be drawn (0×0, say) stays a blank canvas of its size.
  for (const [o, c] of pairs<HTMLCanvasElement>('canvas')) try { o.dispatchEvent(new Event('repaint')); c.getContext('2d')?.drawImage(o, 0, 0); } catch { /* blank */ }
  for (const [o, c] of pairs<HTMLVideoElement>('video')) c.replaceWith(still(o));
  copy.style.cssText = `position:absolute;left:${r.left}px;top:${r.top}px;width:${r.width}px;padding:${getComputedStyle(el).padding}`;
  frame.append(copy);
  el.after(frame);
  const a = copy.animate([{ opacity: 1 }, { opacity: 0.12, offset: 0.55 }, { opacity: 0, transform: 'scale(0.985)', filter: 'blur(8px)' }], { duration: 190, easing: 'ease-in', fill: 'forwards' });
  a.onfinish = a.oncancel = () => frame.remove();
  setTimeout(() => frame.remove(), 1500); // if its end never reports, the old page doesn't stay on top
}

/** A video's current frame on a canvas laid out like it; with no frame yet, its poster or its background, as the video showed. */
function still(v: HTMLVideoElement): HTMLCanvasElement {
  const f = Object.assign(document.createElement('canvas'), { width: v.videoWidth || v.clientWidth || 1, height: v.videoHeight || v.clientHeight || 1 }), s = getComputedStyle(v);
  for (const p of ['position', 'inset', 'width', 'height', 'object-fit', 'object-position', 'opacity', 'background-color', 'display', 'border-radius']) f.style.setProperty(p, s.getPropertyValue(p));
  // A cross-origin frame still draws: it only taints the canvas for reading, which nothing does.
  let drawn = false;
  if (v.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) try { f.getContext('2d')?.drawImage(v, 0, 0, f.width, f.height); drawn = true; } catch { /* its background, below */ }
  if (!drawn && v.poster) Object.assign(f.style, { backgroundImage: `url(${JSON.stringify(v.poster)})`, backgroundSize: s.objectFit === 'contain' ? 'contain' : 'cover', backgroundPosition: 'center', backgroundRepeat: 'no-repeat' });
  return f;
}
