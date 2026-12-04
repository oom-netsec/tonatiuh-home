// Revisión independiente (901dc33..f179376). Cada prueba falló antes de su arreglo.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, mandar, test, uid } from './base';

const DIA = 864e5;
const enVivo = async (casa: { sim: (c: object) => Promise<any> }) => { await expect.poll(async () => (await casa.sim({})).oyentes).toBeGreaterThan(0); };
/** Anota todo lo que se anima, desde antes de que exista la página. */
const anota = () => { const w = window as any, a = Element.prototype.animate; w.__n = []; Element.prototype.animate = function (k: any, o: any) { w.__n.push(`${this.tagName}.${this.className}`); return a.call(this, k, o); }; };
const animadas = (page: Page) => page.evaluate(() => (window as any).__n as string[]);
const metrica = (clave: string, puntos: object[], porHora = false) => ({ clave, unidad: 'clientes', porHora, puntos });
const pto = (t: number, v: number | null) => ({ t: new Date(t).toISOString(), v, min: null, max: null });

for (const ruta of ['/', '/equipos', '/equipos/alta', '/pared']) {
  test(`1. prefers-reduced-motion en carga directa de ${ruta}: nada se anima`, async ({ browser, casa }) => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce' }), page = await ctx.newPage();
    await entrar(page, casa);
    await page.addInitScript(anota);
    await ir(page, casa, ruta);
    await page.waitForTimeout(900);
    expect(await animadas(page)).toEqual([]);
    await ctx.close();
  });
  test(`1. «reducir movimiento» en carga directa de ${ruta}: nada se anima`, async ({ page, casa }) => {
    await entrar(page, casa, 'admin', { reducirMovimiento: true });
    await page.addInitScript(anota);
    await ir(page, casa, ruta);
    await page.waitForTimeout(900);
    expect(await animadas(page)).toEqual([]);
  });
}

test('1. en la pared la ventana se cierra: un título que cambia no vuelve a caer', async ({ page, casa }) => {
  await entrar(page, casa);
  await page.addInitScript(anota);
  await ir(page, casa, '/pared');
  await page.waitForTimeout(2500);
  await page.evaluate(() => { (window as any).__n.length = 0; });
  await page.evaluate(async () => { await fetch('/api/v1/sesion', { method: 'DELETE' }); });
  await casa.sim({ cortar: true });
  await expect(page.getByText('Esta pantalla no tiene acceso')).toBeVisible({ timeout: 10_000 });
  await page.evaluate(() => fetch('/api/v1/sesion/pared', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"llave":"ok"}' }));
  await expect(page.locator('.pared')).toBeVisible({ timeout: 15_000 });
  await page.waitForTimeout(400);
  expect((await animadas(page)).filter((x) => x.startsWith('I.'))).toEqual([]);
});

test('2. los movimientos en vivo no se pierden al pasar de 30, ni con otro ruido', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const m = page.locator('.movs li');
  await expect(m).toHaveCount(40);
  await enVivo(casa);
  const t = Date.now();
  for (let i = 0; i < 45; i++) await casa.sim({ evento: 'wifi', datos: { cuando: new Date(t + i * 1000).toISOString(), tipo: 'roaming', objeto: `Aparato ${i}`, equipo: null, de: 'AP Norte', a: 'AP Sur' } });
  await expect(m).toHaveCount(85);
  await expect(m.first()).toContainText('Aparato 44');
  await expect(m.filter({ hasText: /Aparato 0 / })).toHaveCount(1);
});

test('2. al perderse el hilo («todo»), los movimientos se vuelven a pedir', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const m = page.locator('.movs li');
  await expect(m).toHaveCount(40);
  await enVivo(casa);
  // lo que pasó mientras no había hilo: solo lo sabe el servidor
  await page.route('**/api/v1/red/eventos*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, datos: [{ cuando: new Date().toISOString(), tipo: 'roaming', objeto: 'Lo perdido', nombre: 'Lo perdido', equipo: null, de: 'AP Norte', a: 'AP Sur' }, ...x.datos.slice(0, 39)] } }); });
  await casa.sim({ evento: 'wifi', datos: { cuando: new Date().toISOString(), tipo: 'roaming', objeto: 'En vivo', equipo: null, de: 'AP Norte', a: 'AP Sur' } });
  await expect(m.filter({ hasText: 'En vivo' })).toHaveCount(1);
  await casa.sim({ evento: 'inventario', datos: { objeto: 'todo', id: '', revision: 0 } });
  await expect(m.filter({ hasText: 'Lo perdido' })).toHaveCount(1);
  expect(await m.count()).toBeGreaterThanOrEqual(40);
});

test('3. una serie que terminó hace 18 h no dice que hoy vale eso', async ({ page, casa }) => {
  // 1.21: el núcleo manda el hueco al final (un punto sin `v`); la gráfica lo dice, no lo adivina
  const a = Date.now() - DIA, claves = ['ap.AP Norte.clientes', 'ap.AP Sur.clientes'];
  await page.route('**/api/v1/operacion/metricas', (r) => r.fulfill({ json: claves }));
  await page.route(/operacion\/metricas\/.+clientes/, (r) => r.fulfill({ json: r.request().url().includes('Norte') ? metrica(claves[0]!, [pto(a, 3), pto(a + DIA / 4, 4), pto(a + DIA / 4 + 6e4, null)]) : metrica(claves[1]!, [pto(a, 2), pto(a + DIA - 30_000, 2)]) }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion/metricas');
  const g = page.locator('.juntas .plano').first();
  await g.focus();
  await g.press('ArrowRight');
  const globo = page.locator('.globo').first();
  await expect(globo).toContainText(/AP Norte\s*sin dato/);
  await expect(globo).toContainText(/AP Sur\s*2 clientes/);
  await expect(g).toHaveAttribute('aria-label', /AP Norte.*sin dato desde/);
});

test('4. la pared no llama «hoy» a lo de ayer y lo pide de nuevo al pasar la medianoche', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await page.clock.install({ time: new Date('2026-11-29T23:58:30-06:00') });
  let lecturas = 0;
  await page.route('**/api/v1/operacion/proveedor', async (r) => { lecturas++; const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, dias: [{ ...x.dias[0], periodo: '2026-11-29', disponibilidad: 99.12 }] } }); });
  await page.goto(`${casa.base}/pared`);
  await expect(page.getByText('99.12 % hoy')).toBeVisible();
  const antes = lecturas;
  await page.clock.runFor(120_000);
  await expect(page.locator('.dia')).toContainText('30 de noviembre');
  await expect(page.getByText('% hoy')).toHaveCount(0);
  await expect.poll(() => lecturas).toBeGreaterThan(antes);
});

test('4. la pared relee el switch con cada lectura de tráfico y calla si el switch no contesta', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  let n = 0, cpu = 11, error: string | null = null;
  await page.route('**/api/v1/red/switch', async (r) => { n++; const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, cpu, error } }); });
  await page.goto(`${casa.base}/pared`);
  const dato = page.locator('.cifras > div').filter({ hasText: 'Procesador' }).locator('.solo-lector').first();
  await expect(dato).toContainText('11');
  await enVivo(casa);
  const antes = n;
  cpu = 73;
  await casa.sim({ evento: 'trafico', datos: { cuando: new Date().toISOString(), puertos: [] } });
  await expect.poll(() => n).toBeGreaterThan(antes);
  await expect(dato).toContainText('73');
  error = 'no contestó';
  await casa.sim({ evento: 'trafico', datos: { cuando: new Date().toISOString(), puertos: [] } });
  await expect(dato).not.toContainText('73');
});

for (const [n, width, height] of [['barra de arriba', 1194, 834], ['barra de abajo del teléfono', 390, 844]] as const)
  test(`5. en Plus lo que se va no pasa por encima de la ${n}`, async ({ page, casa }) => {
    await page.setViewportSize({ width, height });
    await entrar(page, casa, 'admin', { nivel: 'plus' });
    await ir(page, casa, '/equipos');
    await page.waitForTimeout(1500);
    await page.evaluate(() => scrollTo(0, 260));
    await page.waitForTimeout(300);
    const barra = (await page.locator(width < 1080 ? 'nav.secciones' : 'header.barra').boundingBox())!;
    // lo que se va se fija a la vista: si tapa la barra, la foto de la barra cambia
    await page.evaluate(() => {
      const w = window as any, f = document.startViewTransition.bind(document);
      document.startViewTransition = ((c: () => Promise<void>) => { const t = f(c); w.__t = t.ready.then(() => { for (const a of document.getAnimations()) if ((a.effect as KeyframeEffect).pseudoElement?.includes('old(vieja)')) { a.pause(); a.currentTime = 1; } }); return t; }) as typeof document.startViewTransition;
    });
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Ajustes' }).click();
    await expect.poll(() => page.evaluate(async () => { await (window as any).__t; return document.getAnimations().some((a) => a.playState === 'paused'); })).toBe(true);
    const clip = width < 1080 ? { x: 2, y: barra.y + 4, width: 60, height: barra.height - 8 } : { x: 4, y: 4, width: 200, height: barra.height - 8 };
    const con = await page.screenshot({ clip });
    await page.evaluate(() => { for (const a of document.getAnimations()) if (a.playState === 'paused') a.finish(); });
    await page.waitForTimeout(1200);
    expect(con.equals(await page.screenshot({ clip }))).toBe(true);
  });

const presencia = async (page: Page, franjas: object[]) => {
  await page.route(/casa\/presencia$/, (r) => r.fulfill({ json: [{ equipo: uid(22), nombre: 'Teléfono A', enCasa: true, piso: null, donde: 'AP Norte', vista: new Date().toISOString() }] }));
  await page.route(/casa\/presencia\/.+/, (r) => r.fulfill({ json: franjas }));
};
test('6. sin franjas es «sin dato», no «fuera»; un piso que no se sabe no se pinta como la planta 1', async ({ page, casa }) => {
  await entrar(page, casa);
  await presencia(page, []);
  await ir(page, casa, '/equipos/presencia');
  await expect(page.locator('.linea[role=img]')).toHaveAttribute('aria-label', /Sin dato/);
  await page.unrouteAll();
  await presencia(page, [{ desde: new Date(Date.now() - 36e5 * 4).toISOString(), hasta: new Date().toISOString(), enCasa: true, piso: null }]);
  await page.reload();
  await expect(page.locator('.linea[role=img]')).toHaveAttribute('aria-label', /^En casa,/);
  const pisos = await page.locator('.leyenda i').evaluateAll((l) => l.map((e) => getComputedStyle(e).backgroundColor));
  expect(pisos).not.toContain(await page.locator('.linea[role=img] i:not(.hueco):not(.fuera)').evaluate((e) => getComputedStyle(e).backgroundColor));
});

test('6. la línea del día sigue al reloj aunque la página lleve horas abierta', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  const ya = Date.now();
  await page.clock.install({ time: ya });
  const franja = { desde: new Date(ya - 36e5 * 2).toISOString(), hasta: new Date(ya).toISOString(), enCasa: true, piso: 'pb' };
  await presencia(page, [franja]);
  await ir(page, casa, '/equipos/presencia');
  const izq = () => page.locator('.linea[role=img] i:not(.hueco):not(.fuera)').last().evaluate((e) => parseFloat((e as HTMLElement).style.left));
  expect(await izq()).toBeCloseTo(91.67, 0);
  await page.clock.runFor(6 * 36e5);
  expect(await izq()).toBeCloseTo(66.67, 0);
});

test('7. describir un puerto con aviso lo enseña antes: el PIN se pide una vez', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  let intentos = 0;
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/acciones')) intentos++; });
  await page.getByRole('button', { name: /Gi0\/1:/ }).click();
  await mandar(page, 'Configs', 'Descripción');
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Es el módem');
  await d.getByLabel('Descripción').fill('Modem casa');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Descripción', exact: true }).click();
  await expect(d).toHaveCount(0);
  expect(intentos).toBe(1);
  await expect(page.locator('.curso .caja.hecha')).toContainText(/Descripción en Gi0\/1.*Módem → Modem casa/, { timeout: 10_000 });
});

test('7. con otra acción en curso lo dice y no se pierde lo escrito; el PoE queda «prendido»', async ({ page, casa }) => {
  await casa.sim({ dura: 4000 });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await page.evaluate(() => fetch('/api/v1/acciones', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ accion: 'probar_cable', puerto: 'Gi0/6', valor: null, confirmado: true }) }));
  await expect(d.getByRole('status')).toContainText('Espera a que termine: Probar cable en Gi0/6');
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeDisabled();
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeEnabled({ timeout: 8000 });
  await expect(d.getByLabel('PIN')).toHaveValue('1234');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(page.locator('.curso .caja.hecha').last()).toContainText(/Reiniciar PoE en Gi0\/9.*reiniciado: prendido/, { timeout: 10_000 });
});

test('8. una MAC que nunca se vio se dice en calma; y por cable no hay señal que enseñar', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/expediente/00:00:5e:00:53:fe');
  await expect(page.getByText('Eso nunca se ha visto en la red')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByText('Sin señal guardada.')).toBeVisible();
  const cable = await page.evaluate(async () => (await (await fetch('/api/v1/equipos?limite=500')).json()).datos.find((x: any) => /^Gi/.test(x.interfaces[0]?.donde ?? '')).interfaces[0].mac);
  await ir(page, casa, `/red/expediente/${cable}`);
  await expect(page.getByText('Sin señal guardada.')).toBeVisible();
});

test('9. el foco se ve también sobre el punto de acceso elegido', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const c = page.locator('.cifra').first(), traza = () => c.locator('rect').evaluate((e) => `${getComputedStyle(e).stroke} ${getComputedStyle(e).strokeWidth}`);
  await c.focus();
  await page.keyboard.press('Enter');
  await expect(c).toHaveAttribute('aria-pressed', 'true');
  const con = await traza();
  await c.evaluate((e) => (e as SVGElement).blur());
  expect(con).not.toBe(await traza());
});

test('10. «Vista» ordena de la más nueva a la más vieja, lo vacío al final, y lleva flecha', async ({ page, casa }) => {
  await page.route('**/api/v1/red/direcciones', async (r) => { const x = await (await r.fetch()).json(); let k = 0; await r.fulfill({ json: { ...x, direcciones: x.direcciones.map((d: any) => (d.mac ? { ...d, vista: k++ % 3 === 0 ? null : new Date(Date.now() - k * 36e5).toISOString() } : d)) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const th = page.locator('th').last(), ultima = async () => page.locator('tbody tr td:last-child').allTextContents();
  await th.getByRole('button').click();
  await expect(th.locator('.flecha.puesta')).toHaveCount(1);
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const a = await ultima(), vacia = (x: string) => !/hace|ahora|min/.test(x);
  expect(vacia(a[0]!)).toBe(false);
  expect(vacia(a.at(-1)!)).toBe(true);
  await th.getByRole('button').click();
  const b = await ultima();
  expect(vacia(b[0]!)).toBe(false);
  expect(vacia(b.at(-1)!)).toBe(true);
  expect(b[0]).toBe(a.filter((x) => !vacia(x)).at(-1));
});

test('11. un título de puros espacios no truena', async ({ page, casa, quejas }) => {
  await page.route(/\/equipos\/[0-9a-f-]{36}$/, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, nombre: '   ' } }); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.locator('tbody a').first().click();
  await page.waitForTimeout(1200);
  expect(quejas).toEqual([]);
});

test('12. dos toques a «Reactivar» piden una sola vez', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.getByRole('button', { name: 'Retirados' }).click();
  let n = 0;
  await page.route(/\/retiro$/, async (r) => { n++; await new Promise((x) => setTimeout(x, 600)); await r.continue(); });
  const b = page.getByRole('button', { name: 'Reactivar' }).first();
  await b.waitFor();
  await b.evaluate((e) => { (e as HTMLElement).click(); (e as HTMLElement).click(); });
  await expect(page.getByText('De vuelta en uso.')).toBeVisible();
  expect(n).toBe(1);
});

test('13. con cinco puntos de acceso se ven los cinco', async ({ page, casa }) => {
  const claves = [1, 2, 3, 4, 5].map((n) => `ap.Punto ${n}.clientes`);
  await page.route('**/api/v1/operacion/metricas', (r) => r.fulfill({ json: claves }));
  await page.route(/operacion\/metricas\/.+clientes/, (r) => r.fulfill({ json: metrica('x', [pto(Date.now() - 36e5, 3), pto(Date.now(), 4)]) }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion/metricas');
  for (const n of [1, 2, 3, 4, 5]) await expect(page.locator('.juntas figcaption').filter({ hasText: `Punto ${n}` })).toHaveCount(1);
});

test('13. si falla una serie de la computadora, la otra se queda', async ({ page, casa }) => {
  await page.route(/operacion\/metricas\/pc\..+ram/, (r) => r.fulfill({ status: 503, json: { codigo: 'sin_datos', mensaje: 'Sin datos', idPeticion: uid(1) } }));
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.locator('.plano[aria-label^="Procesador"]')).toBeVisible();
  await expect(page.getByText('Memoria: no se pudo leer.')).toBeVisible();
});

test('14. el telón sale del sol aunque la página sea larga', async ({ page, casa }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.addInitScript(() => {
    const w = window as any, a = Element.prototype.animate;
    Element.prototype.animate = function (k: any, o: any) { if (k?.[0]?.clipPath) { const s = document.querySelector('.entrada .sol')!.getBoundingClientRect(), c = this.getBoundingClientRect(); w.__telon = { k: k.map((x: any) => x.clipPath), sol: [s.left + s.width / 2 - c.left, s.top + s.height / 2 - c.top], alto: c.height }; } return a.call(this, k, o); };
  });
  await entrar(page, casa, 'admin', { nivel: 'plus' });
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.entrada'));
  await page.goto(`${casa.base}/equipos`);
  await page.locator('.entrada').waitFor();
  await page.locator('.entrada').waitFor({ state: 'detached' });
  const t = await page.evaluate(() => (window as any).__telon);
  expect(t.alto).toBeGreaterThan(1500);
  const n = /circle\((?<r>[\d.]+)px at (?<x>[\d.]+)px (?<y>[\d.]+)px\)/;
  const fin = n.exec(t.k[1])?.groups;
  expect(fin, t.k[1]).toBeTruthy();
  expect(Number(fin!.x)).toBeCloseTo(t.sol[0], 0);
  expect(Number(fin!.y)).toBeCloseTo(t.sol[1], 0);
  expect(Number(fin!.r)).toBeGreaterThanOrEqual(Math.hypot(195, 422));
});

test('si una animación nunca avisa que terminó, todo queda visible y tocable', async ({ page, casa }) => {
  await page.addInitScript(() => { Object.defineProperty(Animation.prototype, 'finished', { get: () => new Promise(() => {}) }); });
  await entrar(page, casa, 'admin', { nivel: 'plus' });
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.entrada'));
  await page.goto(`${casa.base}/operacion`);
  await page.locator('.entrada').waitFor();
  await page.locator('.entrada').waitFor({ state: 'detached' });
  await page.waitForTimeout(2500);
  await expect(page.locator('.casco')).not.toHaveClass(/abriendo/);
  await expect(page.locator('h1 i')).toHaveCount(0);
  await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click();
  await expect(page).toHaveURL(/equipos/);
  await expect(page.locator('h1')).toHaveText('Equipos');
});
