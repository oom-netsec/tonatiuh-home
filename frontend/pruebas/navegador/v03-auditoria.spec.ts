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

test('low: a PIN dialog left open closes when the session is gone', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/usuarios');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre', { exact: true }).fill('Visita');
  await d.getByLabel('Usuario', { exact: true }).fill('visita');
  await d.getByLabel(/^Contraseña/).fill('una-contrasena-larga');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await expect(page.getByRole('dialog').getByLabel('PIN')).toBeVisible();
  // The session expired meanwhile: the request comes back 401.
  await page.route('**/api/v1/ajustes/usuarios', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 401, json: { codigo: 'sin_sesion', mensaje: 'Entra primero', idPeticion: '-' } }) : r.fallback()));
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Crear' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  await expect(page.getByLabel('PIN')).toHaveCount(0);
});

test('low: when the server refuses a new user, what was typed comes back with the reason', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/usuarios');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre', { exact: true }).fill('Otra admin');
  await d.getByLabel('Usuario', { exact: true }).fill('admin');
  await d.getByLabel(/^Contraseña/).fill('una-contrasena-larga');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Crear' }).click();
  await expect(page.getByRole('dialog').getByRole('alert')).toHaveText('Ya hay un usuario «admin»');
  await expect(page.getByRole('dialog').getByLabel('Nombre', { exact: true })).toHaveValue('Otra admin');
  await expect(page.getByRole('dialog').getByLabel(/^Contraseña/)).toHaveValue('una-contrasena-larga');
});

test('low: a camera that is forbidden is not asked for again and again', async ({ page, casa }) => {
  let pedidas = 0;
  await page.route('**/api/v1/camaras/*/flujo', (r) => { pedidas++; return r.fulfill({ status: 403, json: { codigo: 'sin_permiso', mensaje: 'Tu rol no puede', idPeticion: '-' } }); });
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  await page.getByRole('button', { name: 'Encender todas' }).click();
  await page.waitForTimeout(5000);
  const n = (await page.locator('.camara').count());
  expect(pedidas).toBeLessThanOrEqual(n); // one try per camera, no retry loop
});

test('low: a ticked MAC that is no longer pending is unticked', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await page.getByRole('checkbox', { name: /00:00:5e:00:53:5a/ }).check();
  await expect(page.getByRole('button', { name: 'Aprobar 1', exact: true })).toBeVisible();
  await page.route('**/api/v1/equipos/por-aprobar', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.filter((m: { mac: string }) => m.mac !== '00:00:5e:00:53:5a') }); });
  await casa.sim({ evento: 'inventario', datos: { objeto: 'equipo', id: '', revision: 9 } });
  await expect(page.getByRole('checkbox', { name: /00:00:5e:00:53:5a/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Aprobar 1', exact: true })).toHaveCount(0);
});

test('low: a device with no place can be put on the plan with the keyboard alone', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  const boton = page.locator('.bandeja li', { hasText: 'Foco del pasillo' }).getByRole('button', { name: 'Poner en el plano' });
  await boton.focus();
  const pide = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/equipos/${uid(28)}/lugar`));
  await page.keyboard.press('Enter');
  expect((await pide).postDataJSON()).toMatchObject({ piso: 'pb', x: 400, y: 500 });
  await expect(page.getByRole('button', { name: 'Mover Foco del pasillo' })).toBeFocused();
});

test('low: after a drag is saved, a later change from another screen shows on the plan', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  const m = page.getByRole('button', { name: 'Mover Módem' });
  await m.focus();
  const pide = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith(`/equipos/${uid(1)}/lugar`));
  await page.keyboard.press('ArrowLeft');
  await pide;
  await page.waitForTimeout(300);
  // Another screen moves it far away; the plan follows the server, not the old drag.
  await page.evaluate(async (id) => fetch(`/api/v1/equipos/${id}/lugar`, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ piso: 'pb', x: 700, y: 100, angulo: null, etiqueta: null }) }), uid(1));
  await casa.sim({ evento: 'inventario', datos: { objeto: 'equipo', id: uid(1), revision: 9 } });
  await expect(m).toHaveAttribute('transform', /^translate\(900 700\)$/);
});

test('low: in a browser on another time zone, the schedule still speaks in the house time', async ({ browser, casa }) => {
  await casa.sim({ silencio: true });
  const c = await browser.newContext({ locale: 'es', timezoneId: 'Asia/Tokyo' }), page = await c.newPage();
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await f.getByLabel('Qué hace').selectOption('poe_reiniciar');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status')).toContainText(/Le toca:.*sábado.*04:30/);
  await c.close();
});

test('low: the inventory follows every page, it is not cut at the first one', async ({ page, casa }) => {
  await page.route(/\/api\/v1\/equipos\?/, async (r) => {
    const u = new URL(r.request().url()), cursor = u.searchParams.get('cursor');
    u.searchParams.delete('cursor');
    const x = await (await r.fetch({ url: u.toString() })).json();
    await r.fulfill({ json: cursor ? { datos: x.datos.slice(5), siguiente: null } : { datos: x.datos.slice(0, 5), siguiente: 'resto' } });
  });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await expect(page.locator('tbody tr', { has: page.locator('.principal b', { hasText: /^Disco de red$/ }) })).toBeVisible(); // the 26th: on the second page
});

test('low: «Give it this MAC» on a device with two interfaces asks which one, and changes that one', async ({ page, casa }) => {
  await page.route(/\/api\/v1\/equipos\?/, async (r) => {
    const x = await (await r.fetch()).json();
    for (const e of x.datos) if (e.id === uid(8)) e.interfaces = [{ ...e.interfaces[0] }, { ...e.interfaces[0], id: 'segunda', mac: '00:00:5e:00:53:e8', ip: '192.0.2.188', ipEsperada: null, modoIp: 'dhcp' }];
    await r.fulfill({ json: x });
  });
  await page.route('**/api/v1/equipos/por-aprobar', async (r) => { const x = await (await r.fetch()).json(); x[0].macCambiadaDe = uid(8); await r.fulfill({ json: x }); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await page.getByRole('button', { name: 'Ponerle esta MAC' }).first().click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('¿Cuál interfaz cambió?');
  await d.getByRole('button', { name: /00:00:5e:00:53:e8/ }).click();
  await expect(page.getByRole('dialog')).toContainText('Reemplaza a 00:00:5e:00:53:e8.');
  const pide = page.waitForRequest((x) => x.method() === 'PATCH' && x.url().endsWith(`/equipos/${uid(8)}`));
  await page.getByRole('dialog').getByRole('button', { name: 'Ponerle esta MAC' }).click();
  const macs = (await pide).postDataJSON().cambios.interfaces.map((i: { mac: string }) => i.mac);
  expect(macs).toEqual(['00:00:5e:00:53:08', '00:00:5e:00:53:5a']);
});

test('low: repeated items from the server (two equal steps, two APs with one name) do not break the page', async ({ page, casa, quejas }) => {
  await page.route('**/api/v1/equipos/guias*', (r) => r.fulfill({ json: [{ equipo: 'AP', pasos: ['Revisa el cable', 'Revisa el cable', 'Reinícialo'] }, { equipo: 'AP', pasos: ['Otra vez'] }] }));
  await entrar(page, casa);
  await ir(page, casa, '/equipos/guias');
  await expect(page.locator('li', { hasText: 'Revisa el cable' })).toHaveCount(2);
  await expect(page.locator('li', { hasText: 'Otra vez' })).toHaveCount(1);
  expect(quejas.filter((q) => /each_key_duplicate|duplicate key/i.test(q))).toEqual([]);
});

test('low (tests): an event sent while the page is still opening its live connection is not lost', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  // The live connection opens late on purpose: the event below goes out before it exists.
  await page.route('**/api/v1/eventos*', async (r) => { await new Promise((ok) => setTimeout(ok, 1200)); await r.fallback(); });
  await ir(page, casa, '/equipos');
  await casa.sim({ evento: 'estado', datos: { equipo: uid(3), estado: 'caido', desde: new Date(Date.now() - 60_000).toISOString() } });
  await expect(page.locator('tbody tr', { has: page.locator('.principal b', { hasText: /^AP Norte$/ }) }).locator('[data-e="Estado"] small')).toHaveText('hace 1 min');
});
