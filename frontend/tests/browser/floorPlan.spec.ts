// Recorrido de la app instalada (2026-11-30): orientación, planos completos, portada, computadora apagada e IP fija. Geometría de la casa de ejemplo (simulador/casa-ejemplo.yaml).
import type { Locator, Page } from '@playwright/test';
import { fileURLToPath } from 'node:url';
import { layout } from '../../simulator/home.mjs';
import { login, expect, go, test, uid } from './base';

type Home = { lot: [number, number]; floors: { id: string; title: string; rooms: { name: string; polygon: [number, number][] }[] }[] };
const HOME = layout(fileURLToPath(new URL('../../simulator/example-home.yaml', import.meta.url))) as Home;
const [, BACKGROUND] = HOME.lot;
/** La del dueño: calle a la izquierda, fondo a la derecha, muro exterior arriba (plano_svg.transformacion, girar=True). */
const T = (x: number, y: number) => [BACKGROUND - y, x] as const;
const LOCATION = async (page: Page, n: number) => page.evaluate(async (id) => (await (await fetch(`/api/v1/devices/${id}`)).json()).location as { x: number; y: number; floor: string }, uid(n));
const center = async (l: Locator) => { const b = (await l.boundingBox())!; return [b.x + b.width / 2, b.y + b.height / 2] as const; };
const near = (a: number, b: number, m = 3) => expect(Math.abs(a - b), `${a} ≈ ${b}`).toBeLessThanOrEqual(m);

test('Wi-Fi: equipos y halos con la calle a la izquierda y el muro exterior arriba', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/wifi');
  const svg = page.locator('.wifi-floor-plan svg[role=group]');
  for (const [name, n] of [['AP Norte', 3], ['Sensor de cisterna', 25], ['Cámara Entrada', 14]] as const) {
    const l = await LOCATION(page, n), c = svg.getByRole('link', { name: new RegExp(`^${name},`) }).locator('circle');
    expect([Number(await c.getAttribute('cx')), Number(await c.getAttribute('cy'))]).toEqual([...T(l.x, l.y)]);
  }
  const ap = await LOCATION(page, 3), h = svg.locator('.halo').first();
  const halos = await svg.locator('.halo').evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]));
  expect(halos).toContainEqual([...T(ap.x, ap.y)]);
  expect(await h.getAttribute('r')).toBe('210'); // misma escala en los dos sentidos
  const [gx] = await center(svg.getByText('Sala', { exact: true })), [ex] = await center(svg.getByText('Comedor', { exact: true }));
  expect(gx).toBeLessThan(ex);
  const [, sy] = await center(svg.getByText('Sala', { exact: true })), [, cy] = await center(svg.getByText('Cocina', { exact: true }));
  expect(sy).toBeLessThan(cy);
});

test('distancia y Tiempo: los anillos salen de su punto, sin espejo', async ({ page, home }) => {
  await login(page, home);
  for (const path of ['/network/distance', '/operations/timeline']) {
    await go(page, home, path);
    const l = await LOCATION(page, 4);
    const aps = page.locator('circle.ap');
    await expect(aps.first()).toBeVisible();
    expect(await aps.evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]))).toContainEqual([...T(l.x, l.y)]);
    expect(await page.locator('circle.ring').evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]))).toContainEqual([...T(l.x, l.y)]);
  }
});

test('lugar: tocar el plano pone el punto tocado (ida y vuelta) y el cono mira a donde mira', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(16)}`);
  const svg = page.locator('.floorPlan svg[role=img]');
  await expect(svg.locator('.cone')).toHaveAttribute('transform', /rotate\(225\)/); // 135° en la casa: hacia la calle y el muro exterior
  const [cx, cy] = await center(svg.locator('.here')), k = (await svg.boundingBox())!.width;
  const [ox, oy] = await center(svg.locator('.cone'));
  expect(ox).toBeLessThan(cx); expect(oy).toBeLessThan(cy); expect(k).toBeGreaterThan(300);
  await page.getByRole('button', { name: 'Mover' }).click();
  // Se toca donde debe estar (100, 900): cerca de la calle y del muro exterior.
  const p = await svg.evaluate((s, [x, y]) => { const q = new DOMPoint(x, y).matrixTransform((s as SVGSVGElement).getScreenCTM()!); return [q.x, q.y]; }, T(100, 900));
  await page.mouse.click(p[0]!, p[1]!);
  near(Number(await page.getByLabel('A lo ancho (cm)').inputValue()), 100, 5);
  near(Number(await page.getByLabel('A lo largo (cm)').inputValue()), 900, 5);
  // Y la marca queda en ese mismo punto del dibujo (medido en el dibujo: la página se acomoda al abrir los campos).
  const [mx, my] = (await svg.locator('.here').getAttribute('d'))!.match(/^M([\d.]+) ([\d.-]+)/)!.slice(1).map(Number);
  near(mx!, T(100, 900)[0], 5); near(my! + 20, 100, 5);
});

for (const theme of ['gold', 'ivory']) test(`los tres pisos completos como la referencia (${theme})`, async ({ page, home }) => {
  await login(page, home, 'admin', { theme });
  await go(page, home, '/network/distance');
  for (const floor of HOME.floors) {
    await page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: floor.title }).click();
    const svg = page.locator('.box svg');
    for (const c of floor.rooms) {
      const points = c.polygon.map(([x, y]) => T(x, y).join(',')).join(' ');
      await expect(svg.locator(`polygon[points="${points}"]`), c.name).toHaveCount(1);
      await expect(svg.locator('text', { hasText: new RegExp(`^${c.name}$`) }).first(), c.name).toBeVisible();
    }
    await expect(svg.locator('rect.outline')).toHaveAttribute('width', '1000');
    await expect(svg.locator('polygon.stairs')).toHaveCount(floor.id === 'pb' ? 0 : 1);
    await expect(svg.locator('polygon.pergola')).toHaveCount(floor.id === 'p1' ? 1 : 0);
    await expect(svg.locator('line.entrance')).toHaveCount(floor.id === 'pb' ? 1 : 0);
    await expect(svg.locator('polygon.punteado')).toHaveCount({ pb: 1, p1: 0 }[floor.id]!);
    await expect(svg.getByText('CALLE')).toBeVisible();
  }
  await expect(page.locator('.box svg path.pergola-v')).toHaveCount(1);
  await expect(page.getByText('Escalera llega')).toBeVisible();
  // Terraza del lado de la calle, recámara al fondo
  const [tx] = await center(page.locator('.box svg text', { hasText: /^Terraza$/ })), [qx] = await center(page.locator('.box svg text', { hasText: /^Recámara 1$/ }));
  expect(tx).toBeLessThan(qx);
});

test('Primer piso: donde dos cuartos se traslapan (410 a 420) se ve uno solo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/distance');
  await page.getByRole('button', { name: 'Primer piso' }).click();
  const up = await page.locator('.box svg').evaluate((s, ps) => ps.map(([x, y]) => [...s.querySelectorAll<SVGPolygonElement>('polygon.room')].filter((p) => p.isPointInFill(new DOMPoint(x, y))).at(-1)?.dataset.room), [T(100, 415), T(100, 430), T(100, 405)]);
  expect(up).toEqual(['Recámara 2', 'Recámara 2', 'Recámara 1']);
  expect(await page.locator('.box svg line.wallSegment').count()).toBe(0); // los muros son el filo de cada cuarto, no otra capa encima
});

test('los nombres de los cuartos no quedan bajo un equipo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/wifi');
  for (const t of ['Planta baja', 'Primer piso']) {
    await page.locator('.wifi-floor-plan').getByRole('button', { name: t }).click();
    const n = await page.locator('.wifi-floor-plan svg[role=group]').evaluate((s) => { const c = [...s.querySelectorAll('.eq circle')].map((x) => x.getBoundingClientRect()); return [...s.querySelectorAll('text.name')].filter((x) => { const a = x.getBoundingClientRect(); return c.some((b) => a.left < b.right - 2 && a.right > b.left + 2 && a.top + 4 < b.bottom && a.bottom - 4 > b.top); }).map((x) => x.textContent); });
    expect(n.filter((x) => !x!.startsWith('Escalera'))).toEqual([]);
  }
});

for (const [an, al] of [[390, 844], [834, 1194], [1600, 900]] as const) test(`cuartos a ${an} px: cada nombre se lee y no se encima con otro letrero`, async ({ page, home }) => {
  await page.setViewportSize({ width: an, height: al });
  await login(page, home);
  for (const path of ['/network/wifi', '/network/distance']) {
    await go(page, home, path);
    for (const floor of HOME.floors) {
      await page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: floor.title }).click();
      const svg = page.locator('.sheet svg');
      await expect(svg).toHaveAttribute('data-floor', floor.id);
      const r = await svg.evaluate((s) => {
        const box = (e: Element) => { const b = e.getBoundingClientRect(), m = b.height * 0.22; return { t: e.textContent!, x0: b.left, x1: b.right, y0: b.top + m, y1: b.bottom - m }; };
        const reads = (q: string) => [...s.querySelectorAll(q)].filter((e) => getComputedStyle(e).opacity !== '0').map(box);
        const n = reads('text.name:not(.stair)'), others = reads('.eq text, .rot, .figure rect');
        const k = s.getBoundingClientRect().width / (s as SVGSVGElement).viewBox.baseVal.width;
        return { names: n.map((x) => x.t), px: Math.min(...[...s.querySelectorAll('text.name:not(.stair)')].map((e) => parseFloat(getComputedStyle(e).fontSize) * k)), collides: n.flatMap((a) => others.filter((b) => a.x0 < b.x1 - 1 && a.x1 > b.x0 + 1 && a.y0 < b.y1 && a.y1 > b.y0).map((b) => `${a.t} / ${b.t}`)), line: parseFloat(getComputedStyle(s.querySelector('polygon.room')!).strokeWidth) * k };
      });
      expect(r.names.sort(), `${path} ${floor.id}`).toEqual(floor.rooms.map((c) => c.name).sort());
      expect(r.px, `${path} ${floor.id}`).toBeGreaterThanOrEqual(10.5);
      expect(r.line).toBeGreaterThanOrEqual(2);
      expect(r.collides, `${path} ${floor.id}`).toEqual([]);
      // las cifras de un punto de acceso no tapan la marca de otro equipo
      const covers = await svg.evaluate((s) => [...s.querySelectorAll('.figure rect')].flatMap((q) => { const c = q.getBoundingClientRect(); return [...s.querySelectorAll('.eq circle')].map((e) => e.getBoundingClientRect()).filter((b) => c.left < b.right - 2 && c.right > b.left + 2 && c.top < b.bottom - 2 && c.bottom > b.top + 2).map(() => q.parentElement!.getAttribute('aria-label')); }));
      expect(covers, `${path} ${floor.id}`).toEqual([]);
    }
  }
});

const LENGTH = 'Se cayó solo Uplink-modem (Gi0/8) 3 veces';
/** Un mal día: varios caídos juntos y un incidente de título largo. */
async function badDay(page: Page) {
  const down: Record<string, [string, string, number, number]> = { [uid(17)]: ['DVR', 'p1', 60, 560], [uid(12)]: ['Tapo Patio', 'p1', 90, 575], [uid(21)]: ['Router del cuarto', 'pb', 190, 265], [uid(13)]: ['Tapo Sala', 'pb', 200, 290], [uid(19)]: ['Telefono-1 de la recámara', 'p1', 70, 580] };
  await page.route('**/api/v1/devices?*', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.data) { const c = down[e.id]; if (c) { e.name = c[0]; e.location = { ...e.location, floor: c[1], x: c[2], y: c[3] }; e.state = 'down'; } } await r.fulfill({ json: x }); });
  await page.route('**/api/v1/home', async (r) => { const x = await (await r.fetch()).json(); x.lastOutage = { ...x.lastOutage, title: LENGTH }; for (const e of x.devices) if (down[e.id]) e.state = 'down'; x.presence.forEach((p: { where: string | null }) => { p.where = 'Punto de acceso de la recámara'; }); await r.fulfill({ json: x }); });
}
for (const [an, al] of [[1180, 820], [1194, 834], [1280, 720], [1366, 900], [1440, 900], [1366, 768]] as const) test(`portada a ${an}×${al} con textos largos: nada se sale ni se encima`, async ({ page, home }) => {
  await page.setViewportSize({ width: an, height: al });
  await home.sim({ silence: true });
  await badDay(page);
  await login(page, home);
  await go(page, home, '/');
  await expect(page.getByText(LENGTH)).toBeVisible();
  await page.waitForTimeout(1200);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  const away = await page.locator('.cover .side').evaluate((l) => [...l.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).map((e) => e.textContent));
  expect(away).toEqual([]);
  const line = page.locator('.side a.line');
  const hour = (await line.locator('.dim').boundingBox())!; // la hora del incidente, completa
  expect(hour.x + hour.width).toBeLessThanOrEqual(an);
  expect(await line.locator('.grows').evaluate((e) => e.scrollHeight - e.clientHeight)).toBeLessThanOrEqual(1); // se lee completo
  const boxes = await page.locator('.device.caption .label').evaluateAll((x) => x.map((e) => { const b = e.getBoundingClientRect(); return { t: e.textContent, x0: b.left, x1: b.right, y0: b.top, y1: b.bottom }; }));
  expect(boxes.length).toBeGreaterThanOrEqual(5);
  const over = boxes.flatMap((a, i) => boxes.slice(i + 1).filter((b) => a.x0 < b.x1 && a.x1 > b.x0 && a.y0 < b.y1 && a.y1 > b.y0).map((b) => `${a.t} / ${b.t}`));
  expect(over).toEqual([]);
  const side = (await page.locator('.cover .side').boundingBox())!;
  expect(boxes.filter((c) => c.x1 > side.x && c.y1 > side.y).map((c) => c.t)).toEqual([]);
});

test('sin avisos de consola por etiquetas viejas', async ({ page, home }) => {
  const q: string[] = [];
  page.on('console', (m) => { if (m.type() === 'warning') q.push(m.text()); });
  await login(page, home);
  await go(page, home, '/');
  expect(q.filter((x) => /mobile-web-app/.test(x))).toEqual([]);
  await expect(page.locator('meta[name=mobile-web-app-capable]')).toHaveCount(1);
});

test('computadora apagada: «Sin reportar» y desde cuándo está fuera, sin sonar a falla', async ({ page, home }) => {
  await home.sim({ silence: true });
  const since = new Date(Date.now() - 3 * 36e5).toISOString();
  await page.route('**/api/v1/devices/computers', async (r) => { const x = await (await r.fetch()).json(); x[0] = { device: x[0].device, cpu: null, ram: null, disk: null, uptimeH: null, ssh: null, read: null }; await r.fulfill({ json: x }); });
  await page.route('**/api/v1/devices?*', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.data) if (e.type === 'computer') Object.assign(e, { state: 'down', stateSince: since }); await r.fulfill({ json: x }); });
  await page.route('**/api/v1/home', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.devices) if (e.id === uid(8)) e.state = 'down'; await r.fulfill({ json: x }); });
  await login(page, home);
  await go(page, home, '/devices/connectors');
  const c = page.locator('.silent');
  await expect(c).toContainText('Sin reportar.');
  await expect(c).toContainText(/apagada o fuera de la red desde .*\(hace 3 h\)/);
  await expect(page.getByRole('heading', { name: 'Estación de trabajo' })).toBeVisible();
  await expect(page.locator('dt', { hasText: 'Encendida' })).toHaveCount(0);
});

test('computadora con lectura vieja: no enseña esas cifras como de ahora', async ({ page, home }) => {
  const read = new Date(Date.now() - 2 * 36e5).toISOString();
  await page.route('**/api/v1/devices/computers', async (r) => { const x = await (await r.fetch()).json(); x[0].read = read; await r.fulfill({ json: x }); });
  await login(page, home);
  await go(page, home, '/devices/connectors');
  await expect(page.locator('.silent')).toContainText(/No reporta desde .*\(hace 2 h\)/);
  await expect(page.locator('dt', { hasText: 'Encendida' })).toHaveCount(0);
});

test('IP: la esperada se enseña y se distingue; 169.254 no es una dirección', async ({ page, home }) => {
  await page.route(/\/api\/v1\/devices(\?|\/0197a000[^/]*$)/, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await (await r.fetch()).json();
    for (const e of x.data ?? [x]) {
      if (e.id === uid(3)) Object.assign(e.interfaces[0], { ip: null, ipMode: 'fixed', expectedIp: '192.0.2.4' });
      if (e.id === uid(17)) Object.assign(e.interfaces[0], { ip: '169.254.7.9', ipMode: 'reservation', expectedIp: '192.0.2.10' });
      if (e.id === uid(7)) Object.assign(e.interfaces[0], { ip: '192.0.2.155', ipMode: 'fixed', expectedIp: '192.0.2.17' });
      if (e.id === uid(25)) Object.assign(e.interfaces[0], { ip: '169.254.1.1', ipMode: 'dhcp', expectedIp: null });
    }
    await r.fulfill({ json: x });
  });
  await login(page, home);
  await go(page, home, '/devices');
  const row = (n: string) => page.locator('tbody tr', { has: page.locator('.main b', { hasText: new RegExp(`^${n}$`) }) }).locator('[data-e="Dirección"]');
  await expect(row('AP Norte')).toHaveText(/192\.0\.2\.4\s*fija/);
  await expect(row('Grabador de video')).toHaveText(/192\.0\.2\.10\s*reserva/);
  await expect(row('Grabador de video').locator('.warning-t')).toHaveCount(0);
  await expect(row('Servidor Tonatiuh')).toHaveText(/192\.0\.2\.17\s*se ve en 192\.0\.2\.155/);
  await expect(row('Sensor de cisterna')).toHaveText('—');
  await expect(page.getByText('169.254')).toHaveCount(0);
  await go(page, home, `/devices/${uid(3)}`);
  await expect(page.locator('dl.data').first()).toContainText(/192\.0\.2\.4 fija/);
  await expect(page.locator('dl.data').first()).toContainText('Ahora no se ve en la red');
  await go(page, home, '/network');
  await expect(page.locator(`.svelte-flow__node[data-id="${uid(3)}"]`)).toContainText('192.0.2.4 fija');
});

test('la isométrica y la 3D no están en espejo: calle abajo a la izquierda, muro exterior a la izquierda', async ({ page, home }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await home.sim({ silence: true });
  await login(page, home);
  for (const level of ['base', '3d']) {
    await page.evaluate(async (v) => fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: 'gold', level: v, reduceMotion: false }) }), level);
    await go(page, home, '/');
    if (level === '3d') await page.locator('.home canvas').waitFor({ timeout: 15_000 });
    await page.waitForTimeout(2500);
    const en = async (n: string) => center(page.getByRole('button', { name: new RegExp(`^${n},`) }));
    const [cx, cy] = await en('Cámara Cochera'), [ex, ey] = await en('Impresora de tinta'), [sx, sy] = await en('Sensor de cisterna');
    expect(cx).toBeLessThan(ex); expect(cy).toBeGreaterThan(ey); // la calle, abajo y a la izquierda del fondo
    expect(sx).toBeLessThan(cx); expect(sy).toBeLessThan(cy); // x = 60 (muro exterior) a la izquierda de x = 750 (vecino)
  }
});
