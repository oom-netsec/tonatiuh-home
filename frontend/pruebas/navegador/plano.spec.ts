// Recorrido de la app instalada (2026-11-30): orientación, planos completos, portada, computadora apagada e IP fija. Geometría de la casa de ejemplo (simulador/casa-ejemplo.yaml).
import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import YAML from 'yaml';
import { entrar, expect, ir, test, uid } from './base';

type Casa = { terreno: [number, number]; pisos: { id: string; titulo: string; cuartos: { nombre: string; poligono: [number, number][] }[] }[] };
const CASA = YAML.parse(readFileSync(new URL('../../simulador/casa-ejemplo.yaml', import.meta.url), 'utf8')) as Casa;
const [, FONDO] = CASA.terreno;
/** La del dueño: calle a la izquierda, fondo a la derecha, muro exterior arriba (plano_svg.transformacion, girar=True). */
const T = (x: number, y: number) => [FONDO - y, x] as const;
const LUGAR = async (page: Page, n: number) => page.evaluate(async (id) => (await (await fetch(`/api/v1/equipos/${id}`)).json()).lugar as { x: number; y: number; piso: string }, uid(n));
const centro = async (l: Locator) => { const b = (await l.boundingBox())!; return [b.x + b.width / 2, b.y + b.height / 2] as const; };
const cerca = (a: number, b: number, m = 3) => expect(Math.abs(a - b), `${a} ≈ ${b}`).toBeLessThanOrEqual(m);

test('Wi-Fi: equipos y halos con la calle a la izquierda y el muro exterior arriba', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const svg = page.locator('.plano-wifi svg[role=group]');
  for (const [nombre, n] of [['AP Norte', 3], ['Sensor de cisterna', 25], ['Cámara Entrada', 14]] as const) {
    const l = await LUGAR(page, n), c = svg.getByRole('link', { name: new RegExp(`^${nombre},`) }).locator('circle');
    expect([Number(await c.getAttribute('cx')), Number(await c.getAttribute('cy'))]).toEqual([...T(l.x, l.y)]);
  }
  const ap = await LUGAR(page, 3), h = svg.locator('.halo').first();
  const halos = await svg.locator('.halo').evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]));
  expect(halos).toContainEqual([...T(ap.x, ap.y)]);
  expect(await h.getAttribute('r')).toBe('210'); // misma escala en los dos sentidos
  const [gx] = await centro(svg.getByText('Garage', { exact: true })), [ex] = await centro(svg.getByText('Estudio', { exact: true }));
  expect(gx).toBeLessThan(ex);
  const [, sy] = await centro(svg.getByText('Sala-comedor')), [, cy] = await centro(svg.getByText('Cocina', { exact: true }));
  expect(sy).toBeLessThan(cy);
});

test('distancia y Tiempo: los anillos salen de su punto, sin espejo', async ({ page, casa }) => {
  await entrar(page, casa);
  for (const ruta of ['/red/distancia', '/operacion/tiempo']) {
    await ir(page, casa, ruta);
    const l = await LUGAR(page, 4);
    const aps = page.locator('circle.ap');
    await expect(aps.first()).toBeVisible();
    expect(await aps.evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]))).toContainEqual([...T(l.x, l.y)]);
    expect(await page.locator('circle.anillo').evaluateAll((x) => x.map((e) => [Number(e.getAttribute('cx')), Number(e.getAttribute('cy'))]))).toContainEqual([...T(l.x, l.y)]);
  }
});

test('lugar: tocar el plano pone el punto tocado (ida y vuelta) y el cono mira a donde mira', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(16)}`);
  const svg = page.locator('.plano svg[role=img]');
  await expect(svg.locator('.cono')).toHaveAttribute('transform', /rotate\(225\)/); // 135° en la casa: hacia la calle y el muro exterior
  const [cx, cy] = await centro(svg.locator('.aqui')), k = (await svg.boundingBox())!.width;
  const [ox, oy] = await centro(svg.locator('.cono'));
  expect(ox).toBeLessThan(cx); expect(oy).toBeLessThan(cy); expect(k).toBeGreaterThan(300);
  await page.getByRole('button', { name: 'Mover' }).click();
  // Se toca donde debe estar (100, 1500): cerca de la calle y del muro exterior.
  const p = await svg.evaluate((s, [x, y]) => { const q = new DOMPoint(x, y).matrixTransform((s as SVGSVGElement).getScreenCTM()!); return [q.x, q.y]; }, T(100, 1500));
  await page.mouse.click(p[0]!, p[1]!);
  cerca(Number(await page.getByLabel('A lo ancho (cm)').inputValue()), 100, 5);
  cerca(Number(await page.getByLabel('A lo largo (cm)').inputValue()), 1500, 5);
  // Y la marca queda en ese mismo punto del dibujo (medido en el dibujo: la página se acomoda al abrir los campos).
  const [mx, my] = (await svg.locator('.aqui').getAttribute('d'))!.match(/^M([\d.]+) ([\d.-]+)/)!.slice(1).map(Number);
  cerca(mx!, T(100, 1500)[0], 5); cerca(my! + 20, 100, 5);
});

for (const tema of ['oro', 'marfil']) test(`los tres pisos completos como la referencia (${tema})`, async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { tema });
  await ir(page, casa, '/red/distancia');
  for (const piso of CASA.pisos) {
    await page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: piso.titulo }).click();
    const svg = page.locator('.caja svg');
    for (const c of piso.cuartos) {
      const puntos = c.poligono.map(([x, y]) => T(x, y).join(',')).join(' ');
      await expect(svg.locator(`polygon[points="${puntos}"]`), c.nombre).toHaveCount(1);
      await expect(svg.locator('text', { hasText: new RegExp(`^${c.nombre}$`) }).first(), c.nombre).toBeVisible();
    }
    await expect(svg.locator('rect.contorno')).toHaveAttribute('width', '1600');
    await expect(svg.locator('polygon.escalera')).toHaveCount(piso.id === 'pb' ? 0 : 1);
    await expect(svg.locator('polygon.pergola')).toHaveCount(piso.id === 'p2' ? 1 : 0);
    await expect(svg.locator('line.entrada')).toHaveCount(piso.id === 'pb' ? 1 : 0);
    await expect(svg.locator('polygon.punteado')).toHaveCount({ pb: 0, p1: 1, p2: 2 }[piso.id]!);
    await expect(svg.getByText('CALLE')).toBeVisible();
  }
  await expect(page.locator('.caja svg path.pergola-v')).toHaveCount(1);
  await expect(page.getByText('Escalera llega')).toBeVisible();
  // Terraza del lado de la calle, cuarto al fondo
  const [tx] = await centro(page.locator('.caja svg text', { hasText: /^Terraza$/ })), [qx] = await centro(page.locator('.caja svg text', { hasText: /^Cuarto$/ }));
  expect(tx).toBeLessThan(qx);
});

test('Primer piso: donde dos cuartos se traslapan (584 a 593) se ve uno solo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/distancia');
  await page.getByRole('button', { name: 'Primer piso' }).click();
  const arriba = await page.locator('.caja svg').evaluate((s, ps) => ps.map(([x, y]) => [...s.querySelectorAll<SVGPolygonElement>('polygon.cuarto')].filter((p) => p.isPointInFill(new DOMPoint(x, y))).at(-1)?.dataset.cuarto), [T(100, 588), T(100, 600), T(100, 575)]);
  expect(arriba).toEqual(['Recámara 1', 'Recámara 1', 'Recámara 2']);
  expect(await page.locator('.caja svg line.muro').count()).toBe(0); // los muros son el filo de cada cuarto, no otra capa encima
});

test('los nombres de los cuartos no quedan bajo un equipo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  for (const t of ['Planta baja', 'Primer piso', '2º piso']) {
    await page.locator('.plano-wifi').getByRole('button', { name: t }).click();
    const n = await page.locator('.plano-wifi svg[role=group]').evaluate((s) => { const c = [...s.querySelectorAll('.eq circle')].map((x) => x.getBoundingClientRect()); return [...s.querySelectorAll('text.nombre')].filter((x) => { const a = x.getBoundingClientRect(); return c.some((b) => a.left < b.right - 2 && a.right > b.left + 2 && a.top + 4 < b.bottom && a.bottom - 4 > b.top); }).map((x) => x.textContent); });
    expect(n.filter((x) => !x!.startsWith('Escalera'))).toEqual([]);
  }
});

for (const [an, al] of [[390, 844], [834, 1194], [1600, 900]] as const) test(`cuartos a ${an} px: cada nombre se lee y no se encima con otro letrero`, async ({ page, casa }) => {
  await page.setViewportSize({ width: an, height: al });
  await entrar(page, casa);
  for (const ruta of ['/red/wifi', '/red/distancia']) {
    await ir(page, casa, ruta);
    for (const piso of CASA.pisos) {
      await page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: piso.titulo }).click();
      const svg = page.locator('.hoja svg');
      await expect(svg).toHaveAttribute('data-piso', piso.id);
      const r = await svg.evaluate((s) => {
        const caja = (e: Element) => { const b = e.getBoundingClientRect(), m = b.height * 0.22; return { t: e.textContent!, x0: b.left, x1: b.right, y0: b.top + m, y1: b.bottom - m }; };
        const lee = (q: string) => [...s.querySelectorAll(q)].filter((e) => getComputedStyle(e).opacity !== '0').map(caja);
        const n = lee('text.nombre:not(.esc)'), otros = lee('.eq text, .rot, .cifra rect');
        const k = s.getBoundingClientRect().width / (s as SVGSVGElement).viewBox.baseVal.width;
        return { nombres: n.map((x) => x.t), px: Math.min(...[...s.querySelectorAll('text.nombre:not(.esc)')].map((e) => parseFloat(getComputedStyle(e).fontSize) * k)), choca: n.flatMap((a) => otros.filter((b) => a.x0 < b.x1 - 1 && a.x1 > b.x0 + 1 && a.y0 < b.y1 && a.y1 > b.y0).map((b) => `${a.t} / ${b.t}`)), linea: parseFloat(getComputedStyle(s.querySelector('polygon.cuarto')!).strokeWidth) * k };
      });
      expect(r.nombres.sort(), `${ruta} ${piso.id}`).toEqual(piso.cuartos.map((c) => c.nombre).sort());
      expect(r.px, `${ruta} ${piso.id}`).toBeGreaterThanOrEqual(10.5);
      expect(r.linea).toBeGreaterThanOrEqual(2);
      expect(r.choca, `${ruta} ${piso.id}`).toEqual([]);
      // las cifras de un punto de acceso no tapan la marca de otro equipo
      const tapa = await svg.evaluate((s) => [...s.querySelectorAll('.cifra rect')].flatMap((q) => { const c = q.getBoundingClientRect(); return [...s.querySelectorAll('.eq circle')].map((e) => e.getBoundingClientRect()).filter((b) => c.left < b.right - 2 && c.right > b.left + 2 && c.top < b.bottom - 2 && c.bottom > b.top + 2).map(() => q.parentElement!.getAttribute('aria-label')); }));
      expect(tapa, `${ruta} ${piso.id}`).toEqual([]);
    }
  }
});

const LARGO = 'Se cayó solo Link-to-Proveedor (Gi0/1) 3 veces';
/** Como la casa del dueño: varios caídos juntos y un incidente de título largo. */
async function malDia(page: Page) {
  const caidos: Record<string, [string, string, number, number]> = { [uid(17)]: ['DVR', 'p1', 60, 560], [uid(12)]: ['Tapo Patio', 'p1', 90, 575], [uid(21)]: ['Router estudio', 'pb', 190, 265], [uid(13)]: ['Tapo Sala', 'pb', 200, 290], [uid(19)]: ['Telefono-1 de la recámara', 'p1', 70, 580] };
  await page.route('**/api/v1/equipos?*', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.datos) { const c = caidos[e.id]; if (c) { e.nombre = c[0]; e.lugar = { ...e.lugar, piso: c[1], x: c[2], y: c[3] }; e.estado = 'caido'; } } await r.fulfill({ json: x }); });
  await page.route('**/api/v1/casa', async (r) => { const x = await (await r.fetch()).json(); x.ultimaCaida = { ...x.ultimaCaida, titulo: LARGO }; for (const e of x.equipos) if (caidos[e.id]) e.estado = 'caido'; x.presencia.forEach((p: { donde: string | null }) => { p.donde = 'Punto de acceso de la recámara'; }); await r.fulfill({ json: x }); });
}
for (const [an, al] of [[1180, 820], [1194, 834], [1280, 720], [1366, 900], [1440, 900], [1366, 768]] as const) test(`portada a ${an}×${al} con textos largos: nada se sale ni se encima`, async ({ page, casa }) => {
  await page.setViewportSize({ width: an, height: al });
  await casa.sim({ silencio: true });
  await malDia(page);
  await entrar(page, casa);
  await ir(page, casa, '/');
  await expect(page.getByText(LARGO)).toBeVisible();
  await page.waitForTimeout(1200);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  const fuera = await page.locator('.portada .lado').evaluate((l) => [...l.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).map((e) => e.textContent));
  expect(fuera).toEqual([]);
  const renglon = page.locator('.lado a.renglon');
  const hora = (await renglon.locator('.tenue').boundingBox())!; // la hora del incidente, completa
  expect(hora.x + hora.width).toBeLessThanOrEqual(an);
  expect(await renglon.locator('.crece').evaluate((e) => e.scrollHeight - e.clientHeight)).toBeLessThanOrEqual(1); // se lee completo
  const cajas = await page.locator('.equipo.rotulo .letrero').evaluateAll((x) => x.map((e) => { const b = e.getBoundingClientRect(); return { t: e.textContent, x0: b.left, x1: b.right, y0: b.top, y1: b.bottom }; }));
  expect(cajas.length).toBeGreaterThanOrEqual(5);
  const encima = cajas.flatMap((a, i) => cajas.slice(i + 1).filter((b) => a.x0 < b.x1 && a.x1 > b.x0 && a.y0 < b.y1 && a.y1 > b.y0).map((b) => `${a.t} / ${b.t}`));
  expect(encima).toEqual([]);
  const lado = (await page.locator('.portada .lado').boundingBox())!;
  expect(cajas.filter((c) => c.x1 > lado.x && c.y1 > lado.y).map((c) => c.t)).toEqual([]);
});

test('sin avisos de consola por etiquetas viejas', async ({ page, casa }) => {
  const q: string[] = [];
  page.on('console', (m) => { if (m.type() === 'warning') q.push(m.text()); });
  await entrar(page, casa);
  await ir(page, casa, '/');
  expect(q.filter((x) => /mobile-web-app/.test(x))).toEqual([]);
  await expect(page.locator('meta[name=mobile-web-app-capable]')).toHaveCount(1);
});

test('computadora apagada: «Sin reportar» y desde cuándo está fuera, sin sonar a falla', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const desde = new Date(Date.now() - 3 * 36e5).toISOString();
  await page.route('**/api/v1/equipos/computadoras', async (r) => { const x = await (await r.fetch()).json(); x[0] = { equipo: x[0].equipo, cpu: null, ram: null, disco: null, encendidoH: null, ssh: null, leido: null }; await r.fulfill({ json: x }); });
  await page.route('**/api/v1/equipos?*', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.datos) if (e.tipo === 'computadora') Object.assign(e, { estado: 'caido', estadoDesde: desde }); await r.fulfill({ json: x }); });
  await page.route('**/api/v1/casa', async (r) => { const x = await (await r.fetch()).json(); for (const e of x.equipos) if (e.id === uid(8)) e.estado = 'caido'; await r.fulfill({ json: x }); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  const c = page.locator('.callada');
  await expect(c).toContainText('Sin reportar.');
  await expect(c).toContainText(/apagada o fuera de la red desde .*\(hace 3 h\)/);
  await expect(page.getByRole('heading', { name: 'Estación de trabajo' })).toBeVisible();
  await expect(page.locator('dt', { hasText: 'Encendida' })).toHaveCount(0);
});

test('computadora con lectura vieja: no enseña esas cifras como de ahora', async ({ page, casa }) => {
  const leido = new Date(Date.now() - 2 * 36e5).toISOString();
  await page.route('**/api/v1/equipos/computadoras', async (r) => { const x = await (await r.fetch()).json(); x[0].leido = leido; await r.fulfill({ json: x }); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.locator('.callada')).toContainText(/No reporta desde .*\(hace 2 h\)/);
  await expect(page.locator('dt', { hasText: 'Encendida' })).toHaveCount(0);
});

test('IP: la esperada se enseña y se distingue; 169.254 no es una dirección', async ({ page, casa }) => {
  await page.route(/\/api\/v1\/equipos(\?|\/0197a000[^/]*$)/, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await (await r.fetch()).json();
    for (const e of x.datos ?? [x]) {
      if (e.id === uid(3)) Object.assign(e.interfaces[0], { ip: null, modoIp: 'fija', ipEsperada: '192.0.2.4' });
      if (e.id === uid(17)) Object.assign(e.interfaces[0], { ip: '169.254.7.9', modoIp: 'reserva', ipEsperada: '192.0.2.10' });
      if (e.id === uid(7)) Object.assign(e.interfaces[0], { ip: '192.0.2.155', modoIp: 'fija', ipEsperada: '192.0.2.17' });
      if (e.id === uid(25)) Object.assign(e.interfaces[0], { ip: '169.254.1.1', modoIp: 'dhcp', ipEsperada: null });
    }
    await r.fulfill({ json: x });
  });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  const fila = (n: string) => page.locator('tbody tr', { has: page.locator('.principal b', { hasText: new RegExp(`^${n}$`) }) }).locator('[data-e="Dirección"]');
  await expect(fila('AP Norte')).toHaveText(/192\.0\.2\.4\s*fija/);
  await expect(fila('Grabador de video')).toHaveText(/192\.0\.2\.10\s*reserva/);
  await expect(fila('Grabador de video').locator('.t-aviso')).toHaveCount(0);
  await expect(fila('Servidor Tonatiuh')).toHaveText(/192\.0\.2\.17\s*se ve en 192\.0\.2\.155/);
  await expect(fila('Sensor de cisterna')).toHaveText('—');
  await expect(page.getByText('169.254')).toHaveCount(0);
  await ir(page, casa, `/equipos/${uid(3)}`);
  await expect(page.locator('dl.datos').first()).toContainText(/192\.0\.2\.4 fija/);
  await expect(page.locator('dl.datos').first()).toContainText('Ahora no se ve en la red');
  await ir(page, casa, '/red');
  await expect(page.locator(`.svelte-flow__node[data-id="${uid(3)}"]`)).toContainText('192.0.2.4 fija');
});

test('la isométrica y la 3D no están en espejo: calle abajo a la izquierda, muro exterior a la izquierda', async ({ page, casa }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  for (const nivel of ['base', 'tresd']) {
    await page.evaluate(async (v) => fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: 'oro', nivel: v, reducirMovimiento: false }) }), nivel);
    await ir(page, casa, '/');
    if (nivel === 'tresd') await page.locator('.casa canvas').waitFor({ timeout: 15_000 });
    await page.waitForTimeout(2500);
    const en = async (n: string) => centro(page.getByRole('button', { name: new RegExp(`^${n},`) }));
    const [cx, cy] = await en('Cámara Garage'), [ex, ey] = await en('Impresora de tinta'), [sx, sy] = await en('Sensor de cisterna');
    expect(cx).toBeLessThan(ex); expect(cy).toBeGreaterThan(ey); // la calle, abajo y a la izquierda del fondo
    expect(sx).toBeLessThan(cx); expect(sy).toBeLessThan(cy); // x = 60 (muro exterior) a la izquierda de x = 400 (vecino)
  }
});
