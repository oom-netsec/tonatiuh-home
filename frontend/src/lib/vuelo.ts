// La tarjeta se vuelve su página: se recuerda de dónde salió y la pieza vuela (solo transform) hasta su lugar nuevo.
import type { Attachment } from 'svelte/attachments';
import { nivel } from '#lib/estado/nivel.svelte';

let origen: { id: string; r: DOMRect; t: number } | null = null;
export const despegar = (id: string, el: Element) => { origen = { id, r: el.getBoundingClientRect(), t: performance.now() }; };

export const aterrizar = (id: string): Attachment<HTMLElement> => (el) => {
  const o = origen;
  origen = null;
  if (!o || o.id !== id || performance.now() - o.t > 1500 || nivel.sinMovimiento) return;
  const r = el.getBoundingClientRect();
  if (!r.width) return;
  el.animate([{ transformOrigin: '0 0', transform: `translate(${o.r.left - r.left}px, ${o.r.top - r.top}px) scale(${o.r.width / r.width})` }, { transformOrigin: '0 0', transform: 'none' }], { duration: 720, easing: 'cubic-bezier(0.22, 0.8, 0.2, 1)' });
  nivel.animando(720);
};
