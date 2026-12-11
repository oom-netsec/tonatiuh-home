// The house geometry is requested with a session: neither the public page carries it nor does it stay on the device (Release finding, 2026-12-01).
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { layout } from '../../simulator/home.mjs';
import { build } from '../../src/lib/home/layout';
import { login, expect, go, test } from './base';

const M = layout('simulator/example-home.yaml'), C = build(M);
const BUILD = process.env.BUILD ?? 'build';
const archivos = (d: string): string[] => readdirSync(d).flatMap((n) => { const f = join(d, n); return statSync(f).isDirectory() ? archivos(f) : [f]; });

test('lo que se sirve sin sesión no trae contornos, medidas, trazos, notas ni nombres propios de la casa', () => {
  const all = archivos(BUILD).filter((f) => /\.(js|css|html|json|svg|txt)$/.test(f)).map((f) => [f, readFileSync(f, 'utf8')] as const), no = (s: string) => s.replace(/\s+/g, '');
  const searches = [
    ...M.floors.flatMap((p: any) => p.rooms.flatMap((c: any) => [no(JSON.stringify(c.polygon)), no(JSON.stringify(c.polygon.slice(0, 2))), ...(c.note && /\s/.test(c.note) ? [c.note] : []), ...(/\s/.test(c.name) ? [c.name] : [])])),
    ...M.floors.flatMap((p: any) => [...(p.stairs ? [no(JSON.stringify(p.stairs.polygon))] : []), ...(p.entrance ? [no(JSON.stringify(p.entrance))] : [])]),
    ...C.floors.flatMap((p) => [p.slab, p.shadow, ...p.wallSegments.map((m) => m.d), ...p.rooms.map((c) => c.d)]), no(JSON.stringify(M.lot)),
  ].filter((x) => x.length > 7);
  expect(searches.length).toBeGreaterThan(40);
  expect(searches.filter((b) => all.some(([, t]) => t.includes(b) || no(t).includes(b)))).toEqual([]);
});

test('sin sesión no se pide ni se pinta; con sesión sí, sin caché del navegador; al salir se olvida', async ({ page, home }) => {
  const requested: string[] = [];
  page.on('request', (r) => { if (r.url().endsWith('/home/layout')) requested.push(r.method()); });
  expect((await page.request.get(`${home.base}/api/v1/home/layout`)).status()).toBe(401);
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(home.base);
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(requested).toEqual([]);
  await login(page, home);
  await go(page, home, '/');
  await expect(page.locator('[data-floor], .scene svg, .home svg').first()).toBeVisible();
  expect(requested.length).toBeGreaterThan(0);
  expect((await page.request.get(`${home.base}/api/v1/home/layout`)).headers()['cache-control']).toContain('no-store');
  expect(await page.evaluate((n) => { const g = (s: Storage) => JSON.stringify({ ...s }); return [g(localStorage), g(sessionStorage)].some((t) => t.includes(n)); }, M.floors[0].rooms[0].name)).toBe(false);
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('button', { name: 'Salir' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(await page.locator('main').innerHTML()).not.toContain(M.floors[0].rooms[0].name);
});

test('si la geometría tarda o falla, se entra igual y la casa llega sola después', async ({ page, home, complaints }) => {
  let failure = true;
  await page.route('**/api/v1/home/layout', (r) => (failure ? r.fulfill({ status: 503, json: { code: 'no_data', message: 'Todavía no hay dato', requestId: '-' } }) : r.fallback()));
  await login(page, home);
  for (const path of ['/', '/network/wifi', '/network/distance', '/operations/timeline', '/cameras', '/devices/presence', '/devices/new', '/wall']) { await go(page, home, path); await page.waitForTimeout(250); }
  expect(complaints.filter((q) => !q.includes('503'))).toEqual([]);
  await go(page, home, '/network/distance');
  failure = false;
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Primer piso' })).toBeVisible({ timeout: 15_000 });
});
