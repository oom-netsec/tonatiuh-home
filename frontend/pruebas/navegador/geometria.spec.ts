// La geometría de la casa se pide con sesión: ni la página pública la lleva ni queda en el aparato (hallazgo de Release, 2026-12-01).
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { maqueta } from '../../simulador/casa.mjs';
import { construir } from '../../src/lib/casa/maqueta';
import { entrar, expect, ir, test } from './base';

const M = maqueta('../legado/casa-panel/tools/red/casa.yaml'), C = construir(M);
const BUILD = process.env.BUILD ?? 'build';
const archivos = (d: string): string[] => readdirSync(d).flatMap((n) => { const f = join(d, n); return statSync(f).isDirectory() ? archivos(f) : [f]; });

test('lo que se sirve sin sesión no trae contornos, medidas, trazos, notas ni nombres propios de la casa', () => {
  const todo = archivos(BUILD).filter((f) => /\.(js|css|html|json|svg|txt)$/.test(f)).map((f) => [f, readFileSync(f, 'utf8')] as const), sin = (s: string) => s.replace(/\s+/g, '');
  const busca = [
    ...M.pisos.flatMap((p: any) => p.cuartos.flatMap((c: any) => [sin(JSON.stringify(c.poligono)), sin(JSON.stringify(c.poligono.slice(0, 2))), ...(c.nota && /\s/.test(c.nota) ? [c.nota] : []), ...(/\s/.test(c.nombre) ? [c.nombre] : [])])),
    ...M.pisos.flatMap((p: any) => [...(p.escalera ? [sin(JSON.stringify(p.escalera.poligono))] : []), ...(p.entrada ? [sin(JSON.stringify(p.entrada))] : [])]),
    ...C.pisos.flatMap((p) => [p.losa, p.sombra, ...p.muros.map((m) => m.d), ...p.cuartos.map((c) => c.d)]), sin(JSON.stringify(M.terreno)),
  ].filter((x) => x.length > 7);
  expect(busca.length).toBeGreaterThan(40);
  expect(busca.filter((b) => todo.some(([, t]) => t.includes(b) || sin(t).includes(b)))).toEqual([]);
});

test('sin sesión no se pide ni se pinta; con sesión sí, sin caché del navegador; al salir se olvida', async ({ page, casa }) => {
  const pedidas: string[] = [];
  page.on('request', (r) => { if (r.url().endsWith('/casa/maqueta')) pedidas.push(r.method()); });
  expect((await page.request.get(`${casa.base}/api/v1/casa/maqueta`)).status()).toBe(401);
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(casa.base);
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(pedidas).toEqual([]);
  await entrar(page, casa);
  await ir(page, casa, '/');
  await expect(page.locator('[data-piso], .escena svg, .casa svg').first()).toBeVisible();
  expect(pedidas.length).toBeGreaterThan(0);
  expect((await page.request.get(`${casa.base}/api/v1/casa/maqueta`)).headers()['cache-control']).toContain('no-store');
  expect(await page.evaluate((n) => { const g = (s: Storage) => JSON.stringify({ ...s }); return [g(localStorage), g(sessionStorage)].some((t) => t.includes(n)); }, M.pisos[0].cuartos[0].nombre)).toBe(false);
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('button', { name: 'Salir' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(await page.locator('main').innerHTML()).not.toContain(M.pisos[0].cuartos[0].nombre);
});

test('si la geometría tarda o falla, se entra igual y la casa llega sola después', async ({ page, casa, quejas }) => {
  let falla = true;
  await page.route('**/api/v1/casa/maqueta', (r) => (falla ? r.fulfill({ status: 503, json: { codigo: 'sin_datos', mensaje: 'Todavía no hay dato', idPeticion: '-' } }) : r.fallback()));
  await entrar(page, casa);
  for (const ruta of ['/', '/red/wifi', '/red/distancia', '/operacion/tiempo', '/camaras', '/equipos/presencia', '/equipos/alta', '/pared']) { await ir(page, casa, ruta); await page.waitForTimeout(250); }
  expect(quejas.filter((q) => !q.includes('503'))).toEqual([]);
  await ir(page, casa, '/red/distancia');
  falla = false;
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Primer piso' })).toBeVisible({ timeout: 15_000 });
});
