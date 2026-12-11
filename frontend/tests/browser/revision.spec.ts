// Independent review (901dc33..f179376). Each test failed before its fix.
import type { Page } from '@playwright/test';
import { login, expect, go, send, test, uid } from './base';

const DAY = 864e5;
const live = async (home: { sim: (c: object) => Promise<any> }) => { await expect.poll(async () => (await home.sim({})).listeners).toBeGreaterThan(0); };
/** Records everything that animates, from before the page exists. */
const records = () => { const w = window as any, a = Element.prototype.animate; w.__n = []; Element.prototype.animate = function (k: any, or: any) { w.__n.push(`${this.tagName}.${this.className}`); return a.call(this, k, or); }; };
const animated = (page: Page) => page.evaluate(() => (window as any).__n as string[]);
const metric = (key: string, points: object[], perHour = false) => ({ key, unit: 'clients', perHour, points });
const pt = (t: number, v: number | null) => ({ t: new Date(t).toISOString(), v, min: null, max: null });

for (const path of ['/', '/devices', '/devices/new', '/wall']) {
  test(`1. prefers-reduced-motion en carga directa de ${path}: nada se anima`, async ({ browser, home }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce' }), page = await ctx.newPage();
    await login(page, home);
    await page.addInitScript(records);
    await go(page, home, path);
    await page.waitForTimeout(900);
    expect(await animated(page)).toEqual([]);
    await ctx.close();
  });
  test(`1. «reducir movimiento» en carga directa de ${path}: nada se anima`, async ({ page, home }) => {
    await login(page, home, 'admin', { reduceMotion: true });
    await page.addInitScript(records);
    await go(page, home, path);
    await page.waitForTimeout(900);
    expect(await animated(page)).toEqual([]);
  });
}

test('1. en la pared la ventana se cierra: un título que cambia no vuelve a caer', async ({ page, home }) => {
  await login(page, home);
  await page.addInitScript(records);
  await go(page, home, '/wall');
  await page.waitForTimeout(2500);
  await page.evaluate(() => { (window as any).__n.length = 0; });
  await page.evaluate(async () => { await fetch('/api/v1/session', { method: 'DELETE' }); });
  await home.sim({ cut: true });
  await expect(page.getByText('Esta pantalla no tiene acceso')).toBeVisible({ timeout: 10_000 });
  await page.evaluate(() => fetch('/api/v1/session/wall', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"key":"ok"}' }));
  await expect(page.locator('.wall')).toBeVisible({ timeout: 15_000 });
  await page.waitForTimeout(400);
  expect((await animated(page)).filter((x) => x.startsWith('I.'))).toEqual([]);
});

test('2. los movimientos en vivo no se pierden al pasar de 30, ni con otro ruido', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const m = page.locator('.moves li');
  await expect(m).toHaveCount(40);
  await live(home);
  const t = Date.now();
  for (let i = 0; i < 45; i++) await home.sim({ event: 'wifi', data: { when: new Date(t + i * 1000).toISOString(), type: 'roaming', object: `Aparato ${i}`, device: null, from: 'AP Norte', to: 'AP Sur' } });
  await expect(m).toHaveCount(85);
  await expect(m.first()).toContainText('Aparato 44');
  await expect(m.filter({ hasText: /Aparato 0 / })).toHaveCount(1);
});

test('2. al perderse el hilo («todo»), los movimientos se vuelven a pedir', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const m = page.locator('.moves li');
  await expect(m).toHaveCount(40);
  await live(home);
  // what happened while there was no thread: only the server knows it
  await page.route('**/api/v1/network/events*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, data: [{ when: new Date().toISOString(), type: 'roaming', object: 'Lo perdido', name: 'Lo perdido', device: null, from: 'AP Norte', to: 'AP Sur' }, ...x.data.slice(0, 39)] } }); });
  await home.sim({ event: 'wifi', data: { when: new Date().toISOString(), type: 'roaming', object: 'En vivo', device: null, from: 'AP Norte', to: 'AP Sur' } });
  await expect(m.filter({ hasText: 'En vivo' })).toHaveCount(1);
  await home.sim({ event: 'inventory', data: { object: 'all', id: '', revision: 0 } });
  await expect(m.filter({ hasText: 'Lo perdido' })).toHaveCount(1);
  expect(await m.count()).toBeGreaterThanOrEqual(40);
});

test('3. una serie que terminó hace 18 h no dice que hoy vale eso', async ({ page, home }) => {
  // 1.21: the core sends the gap at the end (a point without `v`); the chart says it, it does not guess it
  const a = Date.now() - DAY, keys = ['ap.AP Norte.clients', 'ap.AP Sur.clients'];
  await page.route('**/api/v1/operations/metrics', (r) => r.fulfill({ json: keys }));
  await page.route(/operations\/metrics\/.+clients/, (r) => r.fulfill({ json: r.request().url().includes('Norte') ? metric(keys[0]!, [pt(a, 3), pt(a + DAY / 4, 4), pt(a + DAY / 4 + 6e4, null)]) : metric(keys[1]!, [pt(a, 2), pt(a + DAY - 30_000, 2)]) }));
  await login(page, home);
  await go(page, home, '/operations/metrics');
  const g = page.locator('.joined .floorPlan').first();
  await g.focus();
  await g.press('ArrowRight');
  const bubble = page.locator('.bubble').first();
  await expect(bubble).toContainText(/AP Norte\s*sin dato/);
  await expect(bubble).toContainText(/AP Sur\s*2 clientes/);
  await expect(g).toHaveAttribute('aria-label', /AP Norte.*sin dato desde/);
});

test('4. la pared no llama «hoy» a lo de ayer y lo pide de nuevo al pasar la medianoche', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await page.clock.install({ time: new Date('2026-11-29T23:58:30Z') });
  let readings = 0;
  await page.route('**/api/v1/operations/provider', async (r) => { readings++; const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, days: [{ ...x.days[0], period: '2026-11-29', availability: 99.12 }] } }); });
  await page.goto(`${home.base}/wall`);
  await expect(page.getByText('99.12 % hoy')).toBeVisible();
  const before = readings;
  await page.clock.runFor(120_000);
  await expect(page.locator('.day')).toContainText('30 de noviembre');
  await expect(page.getByText('% hoy')).toHaveCount(0);
  await expect.poll(() => readings).toBeGreaterThan(before);
});

test('4. la pared relee el switch con cada lectura de tráfico y calla si el switch no contesta', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  let n = 0, cpu = 11, error: string | null = null;
  await page.route('**/api/v1/network/switch', async (r) => { n++; const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, cpu, error } }); });
  await page.goto(`${home.base}/wall`);
  const value = page.locator('.figures > div').filter({ hasText: 'Procesador' }).locator('.viewer-only').first();
  await expect(value).toContainText('11');
  await live(home);
  const before = n;
  cpu = 73;
  await home.sim({ event: 'traffic', data: { when: new Date().toISOString(), ports: [] } });
  await expect.poll(() => n).toBeGreaterThan(before);
  await expect(value).toContainText('73');
  error = 'no contestó';
  await home.sim({ event: 'traffic', data: { when: new Date().toISOString(), ports: [] } });
  await expect(value).not.toContainText('73');
});

for (const [n, width, height] of [['barra de arriba', 1194, 834], ['barra de abajo del teléfono', 390, 844]] as const)
  test(`5. en Plus lo que se va no pasa por encima de la ${n}`, async ({ page, home }) => {
    await page.setViewportSize({ width, height });
    await login(page, home, 'admin', { level: 'plus' });
    await go(page, home, '/devices');
    await page.waitForTimeout(1500);
    await page.evaluate(() => scrollTo(0, 260));
    await page.waitForTimeout(300);
    const bar = (await page.locator(width < 1080 ? 'nav.sections' : 'header.bar').boundingBox())!;
    // what leaves is fixed to the viewport: if it covers the bar, the bar's screenshot changes
    await page.evaluate(() => {
      const w = window as any, f = document.startViewTransition.bind(document);
      document.startViewTransition = ((c: () => Promise<void>) => { const t = f(c); w.__t = t.ready.then(() => { for (const a of document.getAnimations()) if ((a.effect as KeyframeEffect).pseudoElement?.includes('old(old)')) { a.pause(); a.currentTime = 1; } }); return t; }) as typeof document.startViewTransition;
    });
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Ajustes' }).click();
    await expect.poll(() => page.evaluate(async () => { await (window as any).__t; return document.getAnimations().some((a) => a.playState === 'paused'); })).toBe(true);
    const clip = width < 1080 ? { x: 2, y: bar.y + 4, width: 60, height: bar.height - 8 } : { x: 4, y: 4, width: 200, height: bar.height - 8 };
    const withIt = await page.screenshot({ clip });
    await page.evaluate(() => { for (const a of document.getAnimations()) if (a.playState === 'paused') a.finish(); });
    await page.waitForTimeout(1200);
    expect(withIt.equals(await page.screenshot({ clip }))).toBe(true);
  });

const presence = async (page: Page, bands: object[]) => {
  await page.route(/home\/presence$/, (r) => r.fulfill({ json: [{ device: uid(22), name: 'Teléfono A', atHome: true, floor: null, where: 'AP Norte', view: new Date().toISOString() }] }));
  await page.route(/home\/presence\/.+/, (r) => r.fulfill({ json: bands }));
};
test('6. sin franjas es «sin dato», no «fuera»; un piso que no se sabe no se pinta como la planta 1', async ({ page, home }) => {
  await login(page, home);
  await presence(page, []);
  await go(page, home, '/devices/presence');
  await expect(page.locator('.line[role=img]')).toHaveAttribute('aria-label', /Sin dato/);
  await page.unrouteAll();
  await presence(page, [{ since: new Date(Date.now() - 36e5 * 4).toISOString(), until: new Date().toISOString(), atHome: true, floor: null }]);
  await page.reload();
  await expect(page.locator('.line[role=img]')).toHaveAttribute('aria-label', /^En casa,/);
  const floors = await page.locator('.legend i').evaluateAll((l) => l.map((e) => getComputedStyle(e).backgroundColor));
  expect(floors).not.toContain(await page.locator('.line[role=img] i:not(.gap):not(.away)').evaluate((e) => getComputedStyle(e).backgroundColor));
});

test('6. la línea del día sigue al reloj aunque la página lleve horas abierta', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  const already = Date.now();
  await page.clock.install({ time: already });
  const band = { since: new Date(already - 36e5 * 2).toISOString(), until: new Date(already).toISOString(), atHome: true, floor: 'pb' };
  await presence(page, [band]);
  await go(page, home, '/devices/presence');
  const left = () => page.locator('.line[role=img] i:not(.gap):not(.away)').last().evaluate((e) => parseFloat((e as HTMLElement).style.left));
  expect(await left()).toBeCloseTo(91.67, 0);
  await page.clock.runFor(6 * 36e5);
  expect(await left()).toBeCloseTo(66.67, 0);
});

test('7. describir un puerto con aviso lo enseña antes: el PIN se pide una vez', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/switch');
  let attempts = 0;
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/actions')) attempts++; });
  await page.getByRole('button', { name: /Gi0\/8:/ }).click();
  await send(page, 'Configs', 'Descripción');
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Es el módem');
  await d.getByLabel('Descripción').fill('Modem casa');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Descripción', exact: true }).click();
  await expect(d).toHaveCount(0);
  expect(attempts).toBe(1);
  await expect(page.locator('.progress .box.done')).toContainText(/Descripción en Gi0\/8.*Módem → Modem casa/, { timeout: 10_000 });
});

test('7. con otra acción en curso lo dice y no se pierde lo escrito; el PoE queda «prendido»', async ({ page, home }) => {
  await home.sim({ lasts: 4000 });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await page.evaluate(() => fetch('/api/v1/actions', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ action: 'cable_test', port: 'Gi0/6', value: null, confirmed: true }) }));
  await expect(d.getByRole('status')).toContainText('Espera a que termine: Probar cable en Gi0/6');
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeDisabled();
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeEnabled({ timeout: 8000 });
  await expect(d.getByLabel('PIN')).toHaveValue('1234');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(page.locator('.progress .box.done').last()).toContainText(/Reiniciar PoE en Gi0\/9.*reiniciado: prendido/, { timeout: 10_000 });
});

test('8. una MAC que nunca se vio se dice en calma; y por cable no hay señal que enseñar', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/record/00:00:5e:00:53:fe');
  await expect(page.getByText('Eso nunca se ha visto en la red')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByText('Sin señal guardada.')).toBeVisible();
  const cable = await page.evaluate(async () => (await (await fetch('/api/v1/devices?limit=500')).json()).data.find((x: any) => /^Gi/.test(x.interfaces[0]?.where ?? '')).interfaces[0].mac);
  await go(page, home, `/network/record/${cable}`);
  await expect(page.getByText('Sin señal guardada.')).toBeVisible();
});

test('9. el foco se ve también sobre el punto de acceso elegido', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/wifi');
  const c = page.locator('.figure').first(), traces = () => c.locator('rect').evaluate((e) => `${getComputedStyle(e).stroke} ${getComputedStyle(e).strokeWidth}`);
  await c.focus();
  await page.keyboard.press('Enter');
  await expect(c).toHaveAttribute('aria-pressed', 'true');
  const withIt = await traces();
  await c.evaluate((e) => (e as SVGElement).blur());
  expect(withIt).not.toBe(await traces());
});

test('10. «Vista» ordena de la más nueva a la más vieja, lo vacío al final, y lleva flecha', async ({ page, home }) => {
  await page.route('**/api/v1/network/addresses', async (r) => { const x = await (await r.fetch()).json(); let k = 0; await r.fulfill({ json: { ...x, addresses: x.addresses.map((d: any) => (d.mac ? { ...d, view: k++ % 3 === 0 ? null : new Date(Date.now() - k * 36e5).toISOString() } : d)) } }); });
  await login(page, home);
  await go(page, home, '/network/addresses');
  const th = page.locator('th').last(), last = async () => page.locator('tbody tr td:last-child').allTextContents();
  await th.getByRole('button').click();
  await expect(th.locator('.arrow.set')).toHaveCount(1);
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const a = await last(), empty = (x: string) => !/hace|ahora|min/.test(x);
  expect(empty(a[0]!)).toBe(false);
  expect(empty(a.at(-1)!)).toBe(true);
  await th.getByRole('button').click();
  const b = await last();
  expect(empty(b[0]!)).toBe(false);
  expect(empty(b.at(-1)!)).toBe(true);
  expect(b[0]).toBe(a.filter((x) => !empty(x)).at(-1));
});

test('11. un título de puros espacios no truena', async ({ page, home, complaints }) => {
  await page.route(/\/devices\/[0-9a-f-]{36}$/, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, name: '   ' } }); });
  await login(page, home);
  await go(page, home, '/devices');
  await page.locator('tbody a').first().click();
  await page.waitForTimeout(1200);
  expect(complaints).toEqual([]);
});

test('12. dos toques a «Reactivar» piden una sola vez', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices');
  await page.getByRole('button', { name: 'Retirados' }).click();
  let n = 0;
  await page.route(/\/retirement$/, async (r) => { n++; await new Promise((x) => setTimeout(x, 600)); await r.continue(); });
  const b = page.getByRole('button', { name: 'Reactivar' }).first();
  await b.waitFor();
  await b.evaluate((e) => { (e as HTMLElement).click(); (e as HTMLElement).click(); });
  await expect(page.getByText('De vuelta en uso.')).toBeVisible();
  expect(n).toBe(1);
});

test('13. con cinco puntos de acceso se ven los cinco', async ({ page, home }) => {
  const keys = [1, 2, 3, 4, 5].map((n) => `ap.Punto ${n}.clients`);
  await page.route('**/api/v1/operations/metrics', (r) => r.fulfill({ json: keys }));
  await page.route(/operations\/metrics\/.+clients/, (r) => r.fulfill({ json: metric('x', [pt(Date.now() - 36e5, 3), pt(Date.now(), 4)]) }));
  await login(page, home);
  await go(page, home, '/operations/metrics');
  for (const n of [1, 2, 3, 4, 5]) await expect(page.locator('.joined figcaption').filter({ hasText: `Punto ${n}` })).toHaveCount(1);
});

test('13. si falla una serie de la computadora, la otra se queda', async ({ page, home }) => {
  await page.route(/operations\/metrics\/pc\..+ram/, (r) => r.fulfill({ status: 503, json: { code: 'no_data', message: 'Sin datos', requestId: uid(1) } }));
  await login(page, home);
  await go(page, home, '/devices/connectors');
  await expect(page.locator('.floorPlan[aria-label^="Procesador"]')).toBeVisible();
  await expect(page.getByText('Memoria: no se pudo leer.')).toBeVisible();
});

test('14. el telón sale del sol aunque la página sea larga', async ({ page, home }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.addInitScript(() => {
    const w = window as any, a = Element.prototype.animate;
    Element.prototype.animate = function (k: any, or: any) { if (k?.[0]?.clipPath) { const s = document.querySelector('.entrance .sun')!.getBoundingClientRect(), c = this.getBoundingClientRect(); w.curtain = { k: k.map((x: any) => x.clipPath), sun: [s.left + s.width / 2 - c.left, s.top + s.height / 2 - c.top], height: c.height }; } return a.call(this, k, or); };
  });
  await login(page, home, 'admin', { level: 'plus' });
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.intro'));
  await page.goto(`${home.base}/devices`);
  await page.locator('.entrance').waitFor();
  await page.locator('.entrance').waitFor({ state: 'detached' });
  const t = await page.evaluate(() => (window as any).curtain);
  expect(t.height).toBeGreaterThan(1500);
  const n = /circle\((?<r>[\d.]+)px at (?<x>[\d.]+)px (?<y>[\d.]+)px\)/;
  const end = n.exec(t.k[1])?.groups;
  expect(end, t.k[1]).toBeTruthy();
  expect(Number(end!.x)).toBeCloseTo(t.sun[0], 0);
  expect(Number(end!.y)).toBeCloseTo(t.sun[1], 0);
  expect(Number(end!.r)).toBeGreaterThanOrEqual(Math.hypot(195, 422));
});

test('si una animación nunca avisa que terminó, todo queda visible y tocable', async ({ page, home }) => {
  await page.addInitScript(() => { Object.defineProperty(Animation.prototype, 'finished', { get: () => new Promise(() => {}) }); });
  await login(page, home, 'admin', { level: 'plus' });
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.intro'));
  await page.goto(`${home.base}/operations`);
  await page.locator('.entrance').waitFor();
  await page.locator('.entrance').waitFor({ state: 'detached' });
  await page.waitForTimeout(2500);
  await expect(page.locator('.casco')).not.toHaveClass(/opening/);
  await expect(page.locator('h1 i')).toHaveCount(0);
  await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click();
  await expect(page).toHaveURL(/devices/);
  await expect(page.locator('h1')).toHaveText('Equipos');
});
