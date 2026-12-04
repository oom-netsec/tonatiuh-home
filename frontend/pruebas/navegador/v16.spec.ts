// Contrato 1.16 (de la auditoría): lo no comprobado y lo no medido se dicen. Cada prueba falló antes de su cambio.
import { entrar, expect, ir, test, uid } from './base';

test('línea de tiempo: lo que solo dice el syslog sale «según syslog, sin comprobar»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/cambios');
  const li = page.locator('li', { hasText: 'Alguien tocó la configuración' }).first();
  await expect(li.locator('summary')).toContainText('según syslog, sin comprobar');
  await expect(page.locator('li', { hasText: 'Reiniciar enlace en Gi0/9' }).first().locator('summary')).not.toContainText('sin comprobar');
});

test('presencia: el espacio entre franjas es «sin datos», rayado, no «fuera»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/presencia');
  const linea = page.locator('.linea').first();
  await expect(linea.locator('.hueco')).toHaveCount(1);
  await expect(linea.locator('.fuera')).toHaveCount(1);
  await expect(linea).toHaveAttribute('aria-label', /sin datos de \d{1,2}:\d{2} a \d{1,2}:\d{2}/);
});

test('energía: con 0 horas medidas no hay ceros como dato; los huecos del mes se dicen', async ({ page, casa }) => {
  const h = (d: number) => new Date(Date.now() - d * 864e5).toISOString();
  let x: any = { watts: 0, kwhMes: 0, horas: 0, huecos: [{ desde: h(9), hasta: h(1) }], puertos: [{ puerto: 'Gi0/2', descripcion: 'AP Norte', watts: 0, kwhMes: 0 }] };
  await page.route('**/api/v1/operacion/energia', (r) => r.fulfill({ json: x }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion/energia');
  await expect(page.getByText('Este mes no se ha medido nada')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/0\.0 W|0\.0 kWh/);
  await expect(page.locator('main')).toContainText(/Sin datos: del .+ al .+/);
  x = { ...x, watts: 12.5, kwhMes: 3.1, horas: 40 };
  await ir(page, casa, '/operacion/energia');
  await expect(page.locator('main')).toContainText('12.5');
  await expect(page.locator('main')).toContainText(/Sin datos: del .+ al .+/);
});

test('programadas por confirmar: se ven aparte con su aviso; el admin la confirma con PIN y «Entiendo»; el lector no', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/programados');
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

test('programadas por confirmar: el lector las ve pero no las confirma', async ({ page, casa }) => {
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/red/programados');
  await expect(page.getByRole('region', { name: 'Por confirmar' })).toContainText('Gi0/9');
  await expect(page.getByRole('button', { name: /^Confirmar/ })).toHaveCount(0);
});

test('editar una cámara con contraseña: cambiar la IP avisa que sin PIN pasa a «falta»; con PIN se conserva', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const secreto = () => page.evaluate(async (id) => (await (await fetch(`/api/v1/equipos/${id}`)).json()).flujos[0].secreto, uid(15));
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(15)}`);
  expect(await secreto()).toBe('puesto');
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toHaveCount(0);
  await d.getByLabel('IP esperada').first().fill('192.0.2.88');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toBeVisible();
  await d.getByLabel(/PIN/).fill('1234');
  const pide = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await pide).headers()['x-pin']).toBe('1234');
  await expect(d).toHaveCount(0);
  expect(await secreto()).toBe('puesto');
  await expect(page.getByText('192.0.2.88').first()).toBeVisible(); // la página ya tiene la revisión nueva

  await page.getByRole('button', { name: 'Editar' }).click();
  await d.getByLabel('IP esperada').first().fill('192.0.2.89');
  await expect(d.getByText(/contraseña del video pasa a «falta»/)).toBeVisible(); // se avisa antes de guardar sin PIN
  const sinPin = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await sinPin).headers()['x-pin']).toBeUndefined();
  await expect(d).toHaveCount(0);
  expect(await secreto()).toBe('falta');
});


test('presencia: con la página abierta, el reloj que avanza no inventa un «sin datos» al final', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  const ya = Date.now();
  await page.clock.install({ time: ya });
  await page.route('**/api/v1/casa/presencia/*', (r) => r.fulfill({ json: [{ desde: new Date(ya - 36e5 * 3).toISOString(), hasta: new Date(ya).toISOString(), enCasa: true, piso: 'pb' }] }));
  await ir(page, casa, '/equipos/presencia');
  const linea = page.locator('.linea').first();
  const huecoFinal = () => linea.locator('.hueco').evaluateAll((l) => l.filter((e) => parseFloat((e as HTMLElement).style.left) > 50).length);
  expect(await huecoFinal()).toBe(0);
  await page.clock.runFor(30 * 6e4);
  expect(await huecoFinal()).toBe(0);
});

for (const [idioma, tope, topado] of [['es', 'Se llegó al tope de 2048 MACs seguidas', 'Llegaron más de 60 «CONFIG_I» por minuto de un emisor'], ['en', 'Reached the limit of 2,048 tracked MACs', 'More than 60 “CONFIG_I” per minute arrived from one sender']] as const) test(`salud (${idioma}): los hallazgos nuevos macs_tope y config_topado se dicen con su texto y qué revisar`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/operacion');
  const h = page.locator('ul.hall li');
  await expect(h.filter({ hasText: tope })).toHaveCount(1);
  await expect(h.filter({ hasText: topado })).toHaveCount(1);
  await expect(h.filter({ hasText: tope })).toContainText(idioma === 'es' ? 'una inundación de MACs' : 'a MAC flood on an edge port');
  await expect(h.filter({ hasText: topado })).toContainText('Syslog');
});
