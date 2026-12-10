// La tarjeta se vuelve su página: se recuerda de dónde salió y la pieza vuela (solo transform) hasta su lugar nuevo.
import type { Attachment } from 'svelte/attachments';
import { level } from '#lib/state/level.svelte';

let origin: { id: string; r: DOMRect; t: number } | null = null;
export const takeOff = (id: string, el: Element) => { origin = { id, r: el.getBoundingClientRect(), t: performance.now() }; };

export const land = (id: string): Attachment<HTMLElement> => (el) => {
  const or = origin;
  origin = null;
  if (!or || or.id !== id || performance.now() - or.t > 1500 || level.noMotion) return;
  const r = el.getBoundingClientRect();
  if (!r.width) return;
  el.animate([{ transformOrigin: '0 0', transform: `translate(${or.r.left - r.left}px, ${or.r.top - r.top}px) scale(${or.r.width / r.width})` }, { transformOrigin: '0 0', transform: 'none' }], { duration: 720, easing: 'cubic-bezier(0.22, 0.8, 0.2, 1)' });
  level.animating(720);
};
