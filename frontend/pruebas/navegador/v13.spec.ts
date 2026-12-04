// Contrato 1.3: lo que no se sabe se dice «sin dato»; nunca 0 ni −100.
import { entrar, expect, ir, test, uid } from './base';
const MAC = '00:00:5e:00:53:5a'; // conectado, sin medir todavía
const INVENTADO = /-100|−100|\bnull\b|undefined|NaN|0 Mb\/s|SNR 0|canal 0|— Mb|— dBm/;

test('un cliente sin medir: tabla, detalle, sin identificar y Tiempo dicen «sin dato»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const fila = page.locator('tbody tr', { has: page.locator(`a[href="/red/expediente/${MAC}"]`) });
  await expect(fila.locator('td').nth(1)).toContainText('sin dato');
  for (const n of [3, 4, 5]) await expect(fila.locator('td').nth(n)).toHaveText('sin dato');
  expect(await fila.innerText()).not.toMatch(INVENTADO);
  await expect(page.getByText(/Señal promedio de la casa: -5\d dBm/)).toBeVisible();
  await page.getByPlaceholder('Nombre, IP, MAC o red').fill('null');
  await expect(fila).toHaveCount(0);
  await ir(page, casa, `/red/expediente/${MAC}`);
  for (const n of ['Señal', 'Ruido', 'Red', 'Banda', 'Velocidad']) await expect(page.locator('.datos div', { has: page.locator('dt', { hasText: n }) }).first()).toContainText('sin dato');
  expect(await page.locator('.datos').first().innerText()).not.toMatch(INVENTADO);
  await ir(page, casa, '/equipos/por-aprobar');
  const c = page.locator('li.chica', { hasText: MAC });
  await expect(c).toContainText('sin dato');
  expect(await c.innerText()).not.toMatch(INVENTADO);
  await page.route('**/operacion/foto?*', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: { ...d, clientes: [{ ...d.clientes[0], mac: MAC, nombre: null, equipo: null, ssid: null, banda: null, canal: null, rssi: null, snr: null, mbps: null, calidad: null }] } }); });
  await ir(page, casa, '/operacion/tiempo');
  await expect(page.locator('li', { hasText: MAC })).toContainText('sin dato');
});

test('un punto con clientes y ninguno medido: «Sin señal medida», con su halo y en la leyenda', async ({ page, casa }) => {
  await page.route('**/red/wifi/aps', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: d.map((a: any, i: number) => (i ? a : { ...a, senalPromedio: null, calidad: 'sin_senal' })) }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(page.locator('.aps .ap').first()).toContainText('Sin señal medida');
  await expect(page.locator('.plano-wifi .halo.sin_senal')).toHaveCount(1);
  await expect(page.locator('#halo-sin_senal')).toHaveCount(1);
  await expect(page.locator('.leyenda')).toContainText('Sin señal medida');
  await expect(page.getByRole('button', { name: /^AP Norte: \d clientes$/ })).toBeVisible();
});

test('nadie medido en la casa: no hay promedio', async ({ page, casa }) => {
  await page.route('**/red/wifi/clientes', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: d.map((c: any) => ({ ...c, rssi: null, calidad: null })) }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(page.locator('tbody tr').first()).toContainText('sin dato');
  await expect(page.getByText('Señal promedio de la casa')).toHaveCount(0);
});

test('expediente sin historia: 200 con nulos, en calma y sin 1970', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(27)}`); // «Cámara anterior»: nunca se ha visto
  await expect(page.getByText('Sin historial todavía.')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/1970|Primera vez/);
});

test('imprimir Proveedor: papel blanco, letra negra, barras con su color, tabla como tabla y sin navegación', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/proveedor');
  await page.locator('.dias i').first().waitFor({ state: 'attached' });
  await page.setViewportSize({ width: 688, height: 980 }); // A4 con sus márgenes
  await page.emulateMedia({ media: 'print' });
  const como = (s: string, p: string) => page.locator(s).first().evaluate((e, k) => getComputedStyle(e).getPropertyValue(k), p);
  expect(await como('body', 'background-color')).toBe('rgb(255, 255, 255)');
  for (const s of ['h1', 'td', 'dd', 'dd *']) expect(await como(s, 'color'), s).toBe('rgb(0, 0, 0)');
  expect(await como('dd .metal, dd *', '-webkit-text-fill-color')).toBe('rgb(0, 0, 0)');
  expect(await page.locator('.dias i').evaluateAll((l) => l.filter((e) => getComputedStyle(e).backgroundColor !== 'rgba(0, 0, 0, 0)' || getComputedStyle(e).backgroundImage !== 'none').length)).toBeGreaterThan(0);
  expect(await como('.dias i', 'print-color-adjust')).toBe('exact');
  expect(await como('thead', 'display')).toBe('table-header-group');
  expect(await como('tbody tr', 'display')).toBe('table-row');
  await expect(page.locator('header.barra')).toBeHidden();
  await expect(page.locator('.saltar')).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});
