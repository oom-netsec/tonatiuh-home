// 0.3 audit, frontend findings F1–F4, with the simulator.
import { login, expect, go, test, uid } from './base';

test('F1: a device that just went down says since when from the live change, not the old reading', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices');
  const row = page.locator('tbody tr', { has: page.locator('.main b', { hasText: /^AP Norte$/ }) });
  const since = row.locator('[data-e="Estado"] small');
  await expect(since).toHaveCount(0);
  await home.sim({ event: 'state', data: { device: uid(3), state: 'down', since: new Date(Date.now() - 2 * 60_000).toISOString() } });
  await expect(since).toHaveText('hace 2 min');
});

test('F2: a dBm series with no fixed range is drawn, not flattened at zero', async ({ page, home }) => {
  const now = Date.now(), points = [-52, -67, -81, -60].map((v, i) => ({ t: new Date(now - (4 - i) * 36e5).toISOString(), v, min: null, max: null }));
  await page.route('**/api/v1/operations/metrics/wifi.*', (r) => r.fulfill({ json: { key: 'wifi.00:00:5e:00:53:16.rssi', unit: 'dBm', perHour: false, points } }));
  await login(page, home);
  await go(page, home, `/operations/metrics?key=${encodeURIComponent('wifi.00:00:5e:00:53:16.rssi')}`);
  const d = (await page.locator('path.line').first().getAttribute('d'))!;
  const ys = [...d.matchAll(/[ML][\d.]+ ([\d.]+)/g)].map((m) => Number(m[1]));
  expect(ys).toEqual([52, 67, 81, 60]); // on a −100…0 axis, each value at its height (before: one flat line at the bottom)
});

test('F3: importing a plan says which floors it replaces, and nothing happens until it is accepted', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  let imported = 0;
  page.on('request', (r) => { if (r.url().endsWith('/home/floors/import')) imported++; });
  const floors = [{ id: 'unico', title: 'Departamento', heightCm: 250, wallSegments: [], rooms: [] }];
  await page.locator('input[type=file][accept*="json"]').setInputFiles({ name: 'home.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(floors)) });
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Los pisos de ahora (Planta baja, Primer piso) se reemplazan por los del archivo (Departamento).');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await page.waitForTimeout(300);
  expect(imported).toBe(0);
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Planta baja', 'Primer piso']);
});

test('F4: the wall keeps its key through a network error and gets in on its own', async ({ page, home }) => {
  let outages = 1;
  await page.route('**/api/v1/session/wall', (r) => (outages-- > 0 ? r.abort('internetdisconnected') : r.fallback()));
  await page.goto(`${home.base}/wall#key=llave-de-ensayo`);
  await expect(page.getByRole('heading', { name: /tiene acceso|Esta pantalla/ })).toBeVisible();
  await expect(page.locator('.wall')).toBeVisible({ timeout: 15_000 });
});

test('low: a PIN dialog left open closes when the session is gone', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/users');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre', { exact: true }).fill('Visita');
  await d.getByLabel('Usuario', { exact: true }).fill('visita');
  await d.getByLabel(/^Contraseña/).fill('long-a-password');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await expect(page.getByRole('dialog').getByLabel('PIN')).toBeVisible();
  // The session expired meanwhile: the request comes back 401.
  await page.route('**/api/v1/settings/users', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 401, json: { code: 'no_session', message: 'Entra primero', requestId: '-' } }) : r.fallback()));
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Crear' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  await expect(page.getByLabel('PIN')).toHaveCount(0);
});

test('low: when the server refuses a new user, what was typed comes back with the reason', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/users');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre', { exact: true }).fill('Otra admin');
  await d.getByLabel('Usuario', { exact: true }).fill('admin');
  await d.getByLabel(/^Contraseña/).fill('long-a-password');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Crear' }).click();
  await expect(page.getByRole('dialog').getByRole('alert')).toHaveText('Ya hay un usuario «admin»');
  await expect(page.getByRole('dialog').getByLabel('Nombre', { exact: true })).toHaveValue('Otra admin');
  await expect(page.getByRole('dialog').getByLabel(/^Contraseña/)).toHaveValue('long-a-password');
});

test('low: a camera that is forbidden is not asked for again and again', async ({ page, home }) => {
  let requested = 0;
  await page.route('**/api/v1/cameras/*/stream', (r) => { requested++; return r.fulfill({ status: 403, json: { code: 'no_permission', message: 'Tu rol no puede', requestId: '-' } }); });
  await login(page, home);
  await go(page, home, '/cameras');
  await page.getByRole('button', { name: 'Encender todas' }).click();
  await page.waitForTimeout(5000);
  const n = (await page.locator('.camera').count());
  expect(requested).toBeLessThanOrEqual(n); // one try per camera, no retry loop
});

test('low: a ticked MAC that is no longer pending is unticked', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices/pending');
  await page.getByRole('checkbox', { name: /00:00:5e:00:53:5a/ }).check();
  await expect(page.getByRole('button', { name: 'Aprobar 1', exact: true })).toBeVisible();
  await page.route('**/api/v1/devices/pending', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.filter((m: { mac: string }) => m.mac !== '00:00:5e:00:53:5a') }); });
  await home.sim({ event: 'inventory', data: { object: 'device', id: '', revision: 9 } });
  await expect(page.getByRole('checkbox', { name: /00:00:5e:00:53:5a/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Aprobar 1', exact: true })).toHaveCount(0);
});

test('low: a device with no place can be put on the plan with the keyboard alone', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  const button = page.locator('.tray li', { hasText: 'Foco del pasillo' }).getByRole('button', { name: 'Poner en el plano' });
  await button.focus();
  const asks = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/devices/${uid(28)}/location`));
  await page.keyboard.press('Enter');
  expect((await asks).postDataJSON()).toMatchObject({ floor: 'pb', x: 400, y: 500 });
  await expect(page.getByRole('button', { name: 'Mover Foco del pasillo' })).toBeFocused();
});

test('low: after a drag is saved, a later change from another screen shows on the plan', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  const m = page.getByRole('button', { name: 'Mover Módem' });
  await m.focus();
  const asks = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith(`/devices/${uid(1)}/location`));
  await page.keyboard.press('ArrowLeft');
  await asks;
  await page.waitForTimeout(300);
  // Another screen moves it far away; the plan follows the server, not the old drag.
  await page.evaluate(async (id) => fetch(`/api/v1/devices/${id}/location`, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ floor: 'pb', x: 700, y: 100, angle: null, label: null }) }), uid(1));
  await home.sim({ event: 'inventory', data: { object: 'device', id: uid(1), revision: 9 } });
  await expect(m).toHaveAttribute('transform', /^translate\(900 700\)$/);
});

test('low: in a browser on another time zone, the schedule still speaks in the house time', async ({ browser, home }) => {
  await home.sim({ silence: true });
  const c = await browser.newContext({ locale: 'es', timezoneId: 'Asia/Tokyo' }), page = await c.newPage();
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await f.getByLabel('Qué hace').selectOption('poe_restart');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status')).toContainText(/Le toca:.*sábado.*04:30/);
  await c.close();
});

test('low: the inventory follows every page, it is not cut at the first one', async ({ page, home }) => {
  await page.route(/\/api\/v1\/devices\?/, async (r) => {
    const u = new URL(r.request().url()), cursor = u.searchParams.get('cursor');
    u.searchParams.delete('cursor');
    const x = await (await r.fetch({ url: u.toString() })).json();
    await r.fulfill({ json: cursor ? { data: x.data.slice(5), next: null } : { data: x.data.slice(0, 5), next: 'rest' } });
  });
  await login(page, home);
  await go(page, home, '/devices');
  await expect(page.locator('tbody tr', { has: page.locator('.main b', { hasText: /^Disco de red$/ }) })).toBeVisible(); // the 26th: on the second page
});

test('low: «Give it this MAC» on a device with two interfaces asks which one, and changes that one', async ({ page, home }) => {
  await page.route(/\/api\/v1\/devices\?/, async (r) => {
    const x = await (await r.fetch()).json();
    for (const e of x.data) if (e.id === uid(8)) e.interfaces = [{ ...e.interfaces[0] }, { ...e.interfaces[0], id: 'segunda', mac: '00:00:5e:00:53:e8', ip: '192.0.2.188', expectedIp: null, ipMode: 'dhcp' }];
    await r.fulfill({ json: x });
  });
  await page.route('**/api/v1/devices/pending', async (r) => { const x = await (await r.fetch()).json(); x[0].macChangedFrom = uid(8); await r.fulfill({ json: x }); });
  await login(page, home);
  await go(page, home, '/devices/pending');
  await page.getByRole('button', { name: 'Ponerle esta MAC' }).first().click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('¿Cuál interfaz cambió?');
  await d.getByRole('button', { name: /00:00:5e:00:53:e8/ }).click();
  await expect(page.getByRole('dialog')).toContainText('Reemplaza a 00:00:5e:00:53:e8.');
  const asks = page.waitForRequest((x) => x.method() === 'PATCH' && x.url().endsWith(`/devices/${uid(8)}`));
  await page.getByRole('dialog').getByRole('button', { name: 'Ponerle esta MAC' }).click();
  const macs = (await asks).postDataJSON().changes.interfaces.map((i: { mac: string }) => i.mac);
  expect(macs).toEqual(['00:00:5e:00:53:08', '00:00:5e:00:53:5a']);
});

test('low: repeated items from the server (two equal steps, two APs with one name) do not break the page', async ({ page, home, complaints }) => {
  await page.route('**/api/v1/devices/guides*', (r) => r.fulfill({ json: [{ device: 'AP', steps: ['Revisa el cable', 'Revisa el cable', 'Reinícialo'] }, { device: 'AP', steps: ['Otra vez'] }] }));
  await login(page, home);
  await go(page, home, '/devices/guides');
  await expect(page.locator('li', { hasText: 'Revisa el cable' })).toHaveCount(2);
  await expect(page.locator('li', { hasText: 'Otra vez' })).toHaveCount(1);
  expect(complaints.filter((q) => /each_key_duplicate|duplicate key/i.test(q))).toEqual([]);
});

test('low (tests): an event sent while the page is still opening its live connection is not lost', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  // The live connection opens late on purpose: the event below goes out before it exists.
  await page.route('**/api/v1/events*', async (r) => { await new Promise((ok) => setTimeout(ok, 1200)); await r.fallback(); });
  await go(page, home, '/devices');
  await home.sim({ event: 'state', data: { device: uid(3), state: 'down', since: new Date(Date.now() - 60_000).toISOString() } });
  await expect(page.locator('tbody tr', { has: page.locator('.main b', { hasText: /^AP Norte$/ }) }).locator('[data-e="Estado"] small')).toHaveText('hace 1 min');
});
