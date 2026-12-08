// 0.3 audit, frontend findings F1–F4, with the simulator.
import { entrar, expect, ir, test, uid } from './base';

test('F1: a device that just went down says since when from the live change, not the old reading', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  const fila = page.locator('tbody tr', { has: page.locator('.principal b', { hasText: /^AP Norte$/ }) });
  const desde = fila.locator('[data-e="Estado"] small');
  await expect(desde).toHaveCount(0);
  await casa.sim({ evento: 'estado', datos: { equipo: uid(3), estado: 'caido', desde: new Date(Date.now() - 2 * 60_000).toISOString() } });
  await expect(desde).toHaveText('hace 2 min');
});

test('F2: a dBm series with no fixed range is drawn, not flattened at zero', async ({ page, casa }) => {
  const ahora = Date.now(), puntos = [-52, -67, -81, -60].map((v, i) => ({ t: new Date(ahora - (4 - i) * 36e5).toISOString(), v, min: null, max: null }));
  await page.route('**/api/v1/operacion/metricas/wifi.*', (r) => r.fulfill({ json: { clave: 'wifi.00:00:5e:00:53:16.rssi', unidad: 'dBm', porHora: false, puntos } }));
  await entrar(page, casa);
  await ir(page, casa, `/operacion/metricas?clave=${encodeURIComponent('wifi.00:00:5e:00:53:16.rssi')}`);
  const d = (await page.locator('path.linea').first().getAttribute('d'))!;
  const ys = [...d.matchAll(/[ML][\d.]+ ([\d.]+)/g)].map((m) => Number(m[1]));
  expect(ys).toEqual([52, 67, 81, 60]); // on a −100…0 axis, each value at its height (before: one flat line at the bottom)
});

test('F3: importing a plan says which floors it replaces, and nothing happens until it is accepted', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  let importados = 0;
  page.on('request', (r) => { if (r.url().endsWith('/casa/pisos/importar')) importados++; });
  const pisos = [{ id: 'unico', titulo: 'Departamento', alturaCm: 250, muros: [], cuartos: [] }];
  await page.locator('input[type=file][accept*="json"]').setInputFiles({ name: 'casa.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(pisos)) });
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Los pisos de ahora (Planta baja, Primer piso) se reemplazan por los del archivo (Departamento).');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await page.waitForTimeout(300);
  expect(importados).toBe(0);
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Planta baja', 'Primer piso']);
});

test('F4: the wall keeps its key through a network error and gets in on its own', async ({ page, casa }) => {
  let caidas = 1;
  await page.route('**/api/v1/sesion/pared', (r) => (caidas-- > 0 ? r.abort('internetdisconnected') : r.fallback()));
  await page.goto(`${casa.base}/pared#llave=llave-de-ensayo`);
  await expect(page.getByRole('heading', { name: /tiene acceso|Esta pantalla/ })).toBeVisible();
  await expect(page.locator('.pared')).toBeVisible({ timeout: 15_000 });
});
