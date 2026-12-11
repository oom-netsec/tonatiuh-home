// Contract 1.16 (from the audit): what is not checked and what is not measured are said. Each test failed before its change.
import { login, expect, go, test, uid } from './base';

test('línea de tiempo: lo que solo dice el syslog sale «según syslog, sin comprobar»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/changes');
  const li = page.locator('li', { hasText: 'Alguien tocó la configuración' }).first();
  await expect(li.locator('summary')).toContainText('según syslog, sin comprobar');
  await expect(page.locator('li', { hasText: 'Reiniciar enlace en Gi0/9' }).first().locator('summary')).not.toContainText('sin comprobar');
});

test('presencia: el espacio entre franjas es «sin datos», rayado, no «fuera»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/presence');
  const line = page.locator('.line').first();
  await expect(line.locator('.gap')).toHaveCount(1);
  await expect(line.locator('.away')).toHaveCount(1);
  await expect(line).toHaveAttribute('aria-label', /sin datos de \d{1,2}:\d{2} a \d{1,2}:\d{2}/);
});

test('energía: con 0 horas medidas no hay ceros como dato; los huecos del mes se dicen', async ({ page, home }) => {
  const h = (d: number) => new Date(Date.now() - d * 864e5).toISOString();
  let x: any = { watts: 0, kwhPerMonth: 0, hours: 0, gaps: [{ since: h(9), until: h(1) }], ports: [{ port: 'Gi0/2', description: 'AP Norte', watts: 0, kwhPerMonth: 0 }] };
  await page.route('**/api/v1/operations/power', (r) => r.fulfill({ json: x }));
  await login(page, home);
  await go(page, home, '/operations/power');
  await expect(page.getByText('Este mes no se ha medido nada')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/0\.0 W|0\.0 kWh/);
  await expect(page.locator('main')).toContainText(/Sin datos: del .+ al .+/);
  x = { ...x, watts: 12.5, kwhPerMonth: 3.1, hours: 40 };
  await go(page, home, '/operations/power');
  await expect(page.locator('main')).toContainText('12.5');
  await expect(page.locator('main')).toContainText(/Sin datos: del .+ al .+/);
});

test('programadas por confirmar: se ven aparte con su aviso; el admin la confirma con PIN y «Entiendo»; el lector no', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/scheduled-changes');
  const sec = page.getByRole('region', { name: 'Por confirmar' });
  const li = sec.locator('li', { hasText: 'Reiniciar PoE en Gi0/9' });
  await expect(li).toContainText('Deja sin red a AP Norte');
  await li.getByRole('button', { name: /^Confirmar/ }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Confirmar' }).click();
  await expect(d).toHaveCount(0);
  await expect(sec).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Próximos' }).locator('li', { hasText: 'Reiniciar PoE en Gi0/9' })).toBeVisible();
});

test('programadas por confirmar: el lector las ve pero no las confirma', async ({ page, home }) => {
  await login(page, home, 'viewer');
  await go(page, home, '/network/scheduled-changes');
  await expect(page.getByRole('region', { name: 'Por confirmar' })).toContainText('Gi0/9');
  await expect(page.getByRole('button', { name: /^Confirmar/ })).toHaveCount(0);
});

test('editar una cámara con contraseña: cambiar la IP avisa que sin PIN pasa a «falta»; con PIN se conserva', async ({ page, home }) => {
  await home.sim({ silence: true });
  const secret = () => page.evaluate(async (id) => (await (await fetch(`/api/v1/devices/${id}`)).json()).streams[0].secret, uid(15));
  await login(page, home);
  await go(page, home, `/devices/${uid(15)}`);
  expect(await secret()).toBe('set');
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toHaveCount(0);
  await d.getByLabel('IP esperada').first().fill('192.0.2.88');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toBeVisible();
  await d.getByLabel(/PIN/).fill('1234');
  const asks = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await asks).headers()['x-pin']).toBe('1234');
  await expect(d).toHaveCount(0);
  expect(await secret()).toBe('set');
  await expect(page.getByText('192.0.2.88').first()).toBeVisible(); // the page already has the new revision

  await page.getByRole('button', { name: 'Editar' }).click();
  await d.getByLabel('IP esperada').first().fill('192.0.2.89');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toBeVisible(); // it warns before saving without a PIN
  const noPin = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await noPin).headers()['x-pin']).toBeUndefined();
  await expect(d).toHaveCount(0);
  expect(await secret()).toBe('missing');
});


test('presencia: con la página abierta, el reloj que avanza no inventa un «sin datos» al final', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  const already = Date.now();
  await page.clock.install({ time: already });
  await page.route('**/api/v1/home/presence/*', (r) => r.fulfill({ json: [{ since: new Date(already - 36e5 * 3).toISOString(), until: new Date(already).toISOString(), atHome: true, floor: 'pb' }] }));
  await go(page, home, '/devices/presence');
  const line = page.locator('.line').first();
  const finalGap = () => line.locator('.gap').evaluateAll((l) => l.filter((e) => parseFloat((e as HTMLElement).style.left) > 50).length);
  expect(await finalGap()).toBe(0);
  await page.clock.runFor(30 * 6e4);
  expect(await finalGap()).toBe(0);
});

for (const [language, limit, capped] of [['es', 'Se llegó al tope de 2,048 MACs seguidas', 'Llegaron más de 60 «CONFIG_I» por minuto de un emisor'], ['en', 'Reached the limit of 2,048 tracked MACs', 'More than 60 “CONFIG_I” per minute arrived from one sender']] as const) test(`salud (${language}): los hallazgos nuevos macs_tope y config_topado se dicen con su texto y qué revisar`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'admin', { language });
  await go(page, home, '/operations');
  const h = page.locator('ul.hall li');
  await expect(h.filter({ hasText: limit })).toHaveCount(1);
  await expect(h.filter({ hasText: capped })).toHaveCount(1);
  await expect(h.filter({ hasText: limit })).toContainText(language === 'es' ? 'una inundación de MACs' : 'a MAC flood on an edge port');
  await expect(h.filter({ hasText: capped })).toContainText('Syslog');
});
