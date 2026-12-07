import type { AddressInfo } from 'node:net';
import type { Server } from 'node:http';
import { expect, test as t, type Page } from '@playwright/test';
import { crear } from '../../simulador/servidor.mjs';
import { servir } from '../../herramientas/servir.mjs';

export interface Casa { base: string; sim: (c: object) => Promise<any> }
const abre = (s: Server) => new Promise<number>((ok) => s.listen(0, '127.0.0.1', () => ok((s.address() as AddressInfo).port)));
const cierra = (s: Server) => new Promise<void>((ok) => { s.closeAllConnections(); s.close(() => ok()); });

/** Cada prueba con su simulador y su servidor (con la CSP de verdad): nadie le mueve los datos a otra. */
export const test = t.extend<{ casa: Casa; quejas: string[] }>({
  casa: async ({ page }, use) => {
    const a = crear().servidor as Server, pa = await abre(a), w = servir(`http://127.0.0.1:${pa}`) as Server, pw = await abre(w);
    await use({ base: `http://localhost:${pw}`, sim: async (c) => (await fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(c) })).json() });
    await page.unrouteAll({ behavior: 'ignoreErrors' }); // una ruta a medias no es una falla
    await cierra(w);
    await cierra(a);
  },
  quejas: async ({ page }, use) => {
    const q: string[] = [];
    page.on('console', (m) => { if (m.type() === 'error' && !/status of 4\d\d/.test(m.text())) q.push(m.text()); });
    page.on('pageerror', (e) => q.push(`pageerror: ${e.message}`));
    await use(q);
  },
});
export { expect } from '@playwright/test';

export async function entrar(page: Page, casa: Casa, usuario: 'admin' | 'lector' = 'admin', prefs: object = {}) {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(`${casa.base}/`);
  await page.evaluate(async ([u, p]) => {
    const h = { 'content-type': 'application/json' };
    await fetch('/api/v1/sesion', { method: 'POST', headers: h, body: JSON.stringify({ usuario: u, contrasena: 'x' }) });
    await fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: h, body: JSON.stringify({ tema: 'oro', nivel: 'base', reducirMovimiento: false, ...(p as object) }) });
  }, [usuario, prefs] as const);
}

export const ir = async (page: Page, casa: Casa, ruta: string) => { await page.goto(casa.base + ruta); await page.locator('h1').first().waitFor(); };
export const uid = (n: number) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;
export const RUTAS = ['/', '/red', '/red/switch', '/red/wifi', '/red/distancia', '/red/vecinos', '/red/direcciones', '/equipos', '/equipos/por-aprobar', '/equipos/en-tu-red', '/equipos/presencia', '/red/expediente/00:00:5e:00:53:18', '/equipos/aparatos', '/equipos/aparatos/agregar', '/ajustes/plano', '/equipos/guias', '/equipos/alta', `/equipos/${uid(16)}`, '/camaras', '/operacion', '/operacion/incidentes', '/operacion/tiempo', '/operacion/respaldos', '/operacion/cambios', '/operacion/auditoria', '/red/switch/plantilla?puerto=Gi0%2F16&plantilla=pc', '/operacion/bitacora', '/operacion/proveedor', '/operacion/energia', '/operacion/metricas', '/operacion/tendencias', '/operacion/reporte', '/red/programados', '/paneles', '/ajustes', '/ajustes/usuarios', '/ajustes/sesiones', '/ajustes/pared', '/ajustes/fuentes', '/ajustes/importar', '/ajustes/acerca', '/pared'];

/** Los dos menús del puerto: abre y elige. */
export async function mandar(page: Page, menu: 'Acciones rápidas' | 'Configs' | 'Quick actions', accion: string) {
  await page.getByRole('button', { name: menu, exact: true }).click();
  await page.getByRole('menuitem', { name: accion }).first().click();
}

/** Si esa acción se puede ahora: abre el menú, mira y lo cierra. */
export async function espera(page: Page, accion: string, puede: boolean, menu = 'Acciones rápidas') {
  await page.getByRole('button', { name: menu, exact: true }).click();
  await expect(page.getByRole('menuitem', { name: accion }).first()).toHaveAttribute('aria-disabled', String(!puede));
  await page.keyboard.press('Escape');
}
