// The indicator that travels to the selection: a streak of light and a spark seen only in transit. It remembers where it was
// even if the strip remounts on another page. Placed with transform; at rest it does nothing.
import type { Attachment } from 'svelte/attachments';
import { level } from '#lib/state/level.svelte';
import { WEIGHT, TRIP } from './timings';

interface Site { x: number; w: number; t: number }
const sites = new Map<string, Site>();
const line = (s: Site) => `translateX(${s.x.toFixed(1)}px) scaleX(${(s.w / 100).toFixed(4)})`;

export const traveler = (key: string): Attachment<HTMLElement> => (nav) => {
  const i = document.createElement('i'), c = document.createElement('i');
  i.className = 'traveler';
  c.className = 'spark-traveler';
  for (const x of [i, c]) x.setAttribute('aria-hidden', 'true');
  nav.append(i, c);
  const set = (travels: boolean) => {
    const a = nav.querySelector<HTMLElement>('[aria-current]');
    i.hidden = !a;
    if (!a) return;
    const s: Site = { x: a.offsetLeft, w: a.offsetWidth, t: performance.now() }, before = sites.get(key);
    i.style.transform = line(s);
    c.style.transform = `translateX(${(s.x + s.w / 2).toFixed(1)}px)`;
    sites.set(key, s);
    if (!travels || !before || level.noMotion || Math.abs(before.x - s.x) + Math.abs(before.w - s.w) < 1) return;
    i.animate([{ transform: line(before) }, { transform: line({ ...s, x: Math.min(s.x, before.x) + Math.abs(s.x - before.x) * 0.35, w: Math.abs(s.x - before.x) * 0.45 + Math.max(s.w, before.w) * 0.7 }), offset: 0.4 }, { transform: line(s) }], { duration: TRIP, easing: WEIGHT });
    c.animate([{ opacity: 0, transform: `translateX(${before.x + before.w / 2}px)` }, { opacity: 1, offset: 0.35 }, { opacity: 0, transform: `translateX(${s.x + s.w / 2}px)` }], { duration: TRIP, easing: WEIGHT });
    level.animating(TRIP);
  };
  set(true);
  const change = new MutationObserver(() => set(true)), size = new ResizeObserver(() => set(false));
  change.observe(nav, { subtree: true, attributes: true, attributeFilter: ['aria-current'] });
  size.observe(nav);
  return () => { change.disconnect(); size.disconnect(); i.remove(); c.remove(); };
};
