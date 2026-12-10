// Contrato 1.3: lo que no se sabe se dice «sin dato»; nunca 0 ni −100.
import { login, expect, go, test, uid } from './base';
const MAC = '00:00:5e:00:53:5a'; // conectado, sin medir todavía
const INVENTED = /-100|−100|\bnull\b|undefined|NaN|0 Mb\/s|SNR 0|canal 0|— Mb|— dBm/;

test('un cliente sin medir: tabla, detalle, sin identificar y Tiempo dicen «sin dato»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/wifi');
  const row = page.locator('tbody tr', { has: page.locator(`a[href="/network/record/${MAC}"]`) });
  await expect(row.locator('td').nth(1)).toContainText('sin dato');
  for (const n of [3, 4, 5]) await expect(row.locator('td').nth(n)).toHaveText('sin dato');
  expect(await row.innerText()).not.toMatch(INVENTED);
  await expect(page.getByText(/Señal promedio de la casa: -5\d dBm/)).toBeVisible();
  await page.getByPlaceholder('Nombre, IP, MAC o red').fill('null');
  await expect(row).toHaveCount(0);
  await go(page, home, `/network/record/${MAC}`);
  for (const n of ['Señal', 'Ruido', 'Red', 'Banda', 'Velocidad']) await expect(page.locator('.data div', { has: page.locator('dt', { hasText: n }) }).first()).toContainText('sin dato');
  expect(await page.locator('.data').first().innerText()).not.toMatch(INVENTED);
  await go(page, home, '/devices/pending');
  const c = page.locator('li.small', { hasText: MAC });
  await expect(c).toContainText('sin dato');
  expect(await c.innerText()).not.toMatch(INVENTED);
  await page.route('**/operations/snapshot?*', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: { ...d, clients: [{ ...d.clients[0], mac: MAC, name: null, device: null, ssid: null, band: null, channel: null, rssi: null, snr: null, mbps: null, quality: null }] } }); });
  await go(page, home, '/operations/timeline');
  await expect(page.locator('li', { hasText: MAC })).toContainText('sin dato');
});

test('un punto con clientes y ninguno medido: «Sin señal medida», con su halo y en la leyenda', async ({ page, home }) => {
  await page.route('**/network/wifi/aps', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: d.map((a: any, i: number) => (i ? a : { ...a, averageSignal: null, quality: 'no_signal' })) }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(page.locator('.aps .ap').first()).toContainText('Sin señal medida');
  await expect(page.locator('.wifi-floor-plan .halo.no_signal')).toHaveCount(1);
  await expect(page.locator('#halo-no_signal')).toHaveCount(1);
  await expect(page.locator('.legend')).toContainText('Sin señal medida');
  await expect(page.getByRole('button', { name: /^AP Norte: \d clientes$/ })).toBeVisible();
});

test('nadie medido en la casa: no hay promedio', async ({ page, home }) => {
  await page.route('**/network/wifi/clients', async (r) => { const x = await r.fetch(), d = await x.json(); await r.fulfill({ json: d.map((c: any) => ({ ...c, rssi: null, quality: null })) }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(page.locator('tbody tr').first()).toContainText('sin dato');
  await expect(page.getByText('Señal promedio de la casa')).toHaveCount(0);
});

test('expediente sin historia: 200 con nulos, en calma y sin 1970', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(27)}`); // «Cámara anterior»: nunca se ha visto
  await expect(page.getByText('Sin historial todavía.')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/1970|Primera vez/);
});

test('imprimir Proveedor: papel blanco, letra negra, barras con su color, tabla como tabla y sin navegación', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/provider');
  await page.locator('.days i').first().waitFor({ state: 'attached' });
  await page.setViewportSize({ width: 688, height: 980 }); // A4 con sus márgenes
  await page.emulateMedia({ media: 'print' });
  const how = (s: string, p: string) => page.locator(s).first().evaluate((e, k) => getComputedStyle(e).getPropertyValue(k), p);
  expect(await how('body', 'background-color')).toBe('rgb(255, 255, 255)');
  for (const s of ['h1', 'td', 'dd', 'dd *']) expect(await how(s, 'color'), s).toBe('rgb(0, 0, 0)');
  expect(await how('dd .metal, dd *', '-webkit-text-fill-color')).toBe('rgb(0, 0, 0)');
  expect(await page.locator('.days i').evaluateAll((l) => l.filter((e) => getComputedStyle(e).backgroundColor !== 'rgba(0, 0, 0, 0)' || getComputedStyle(e).backgroundImage !== 'none').length)).toBeGreaterThan(0);
  expect(await how('.days i', 'print-color-adjust')).toBe('exact');
  expect(await how('thead', 'display')).toBe('table-header-group');
  expect(await how('tbody tr', 'display')).toBe('table-row');
  await expect(page.locator('header.bar')).toBeHidden();
  await expect(page.locator('.skip')).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
});
