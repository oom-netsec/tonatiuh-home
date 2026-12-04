// El indicador que viaja a lo elegido: una raya de luz y una chispa que solo se ve en el trayecto. Recuerda dónde estaba
// aunque la tira se vuelva a montar en otra página. Se coloca con transform; quieto no hace nada.
import type { Attachment } from 'svelte/attachments';
import { nivel } from '#lib/estado/nivel.svelte';
import { PESO, VIAJE } from './tiempos';

interface Sitio { x: number; w: number; t: number }
const sitios = new Map<string, Sitio>();
const raya = (s: Sitio) => `translateX(${s.x.toFixed(1)}px) scaleX(${(s.w / 100).toFixed(4)})`;

export const viajero = (clave: string): Attachment<HTMLElement> => (nav) => {
  const i = document.createElement('i'), c = document.createElement('i');
  i.className = 'viajero';
  c.className = 'viajero-chispa';
  for (const x of [i, c]) x.setAttribute('aria-hidden', 'true');
  nav.append(i, c);
  const poner = (viaja: boolean) => {
    const a = nav.querySelector<HTMLElement>('[aria-current]');
    i.hidden = !a;
    if (!a) return;
    const s: Sitio = { x: a.offsetLeft, w: a.offsetWidth, t: performance.now() }, antes = sitios.get(clave);
    i.style.transform = raya(s);
    c.style.transform = `translateX(${(s.x + s.w / 2).toFixed(1)}px)`;
    sitios.set(clave, s);
    if (!viaja || !antes || nivel.sinMovimiento || Math.abs(antes.x - s.x) + Math.abs(antes.w - s.w) < 1) return;
    i.animate([{ transform: raya(antes) }, { transform: raya({ ...s, x: Math.min(s.x, antes.x) + Math.abs(s.x - antes.x) * 0.35, w: Math.abs(s.x - antes.x) * 0.45 + Math.max(s.w, antes.w) * 0.7 }), offset: 0.4 }, { transform: raya(s) }], { duration: VIAJE, easing: PESO });
    c.animate([{ opacity: 0, transform: `translateX(${antes.x + antes.w / 2}px)` }, { opacity: 1, offset: 0.35 }, { opacity: 0, transform: `translateX(${s.x + s.w / 2}px)` }], { duration: VIAJE, easing: PESO });
    nivel.animando(VIAJE);
  };
  poner(true);
  const cambio = new MutationObserver(() => poner(true)), talla = new ResizeObserver(() => poner(false));
  cambio.observe(nav, { subtree: true, attributes: true, attributeFilter: ['aria-current'] });
  talla.observe(nav);
  return () => { cambio.disconnect(); talla.disconnect(); i.remove(); c.remove(); };
};
