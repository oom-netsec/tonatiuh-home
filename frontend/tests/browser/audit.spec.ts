// Audit of main ff42a98 (FRONTEND): what is not measured is not presented as a measurement. Each test failed before its change.
import { login, expect, go, test, uid } from './base';

test('máquina del tiempo sin Wi-Fi cerca de ese momento: no son «0 clientes» ni «Nadie»', async ({ page, home }) => {
  await page.route('**/operations/snapshot?*', async (r) => { const d = await (await r.fetch()).json(); await r.fulfill({ json: { ...d, wifiSince: null, clients: [] } }); });
  await login(page, home);
  await go(page, home, '/operations/timeline');
  await expect(page.getByText('No hay datos de Wi-Fi cerca de ese momento.').first()).toBeVisible();
  const clients = page.locator('.clock dt', { hasText: 'Clientes' }).locator('+ dd');
  await expect(clients.locator('.viewer-only')).not.toHaveText('0');
  await expect(page.getByText('Nadie.')).toHaveCount(0);
  await expect(page.getByRole('heading', { name: /0 clientes/ })).toHaveCount(0);
});

test('equipo tras un 409: «Seguir con lo mío» solo pone lo que toqué; el nombre, la vigilancia y las notas del otro se quedan y se enseñan como suyos', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${uid(16)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modelo').fill('Modelo mío');
  const own = await page.evaluate(async () => { const id = location.pathname.split('/').pop(); const e = await (await fetch(`/api/v1/devices/${id}`)).json(); const monitoring = { ...e.monitoring, offOnPurpose: !e.monitoring.offOnPurpose }; await fetch(`/api/v1/devices/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, changes: { name: 'Nombre del otro', type: e.type, monitoring, notes: 'de otro' } }) }); return monitoring; });
  await d.getByRole('button', { name: 'Guardar' }).click();
  const table = d.locator('table');
  await expect(table).toContainText('Vigilancia');
  await expect(table.locator('tr', { hasText: 'Nombre del otro' })).toContainText('sin tocar');
  await expect(table.locator('tr', { hasText: 'Modelo mío' })).toBeVisible();
  await d.getByRole('button', { name: 'Seguir con lo mío' }).click();
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Nombre del otro' })).toBeVisible();
  const final = await page.evaluate(async () => (await fetch(`/api/v1/devices/${location.pathname.split('/').pop()}`)).json());
  expect(final.monitoring).toEqual(own);
  expect(final.notes).toBe('de otro');
  expect(final.model).toBe('Modelo mío');
});

test('equipo tras un 409: con «Usar lo guardado», lo de base es lo guardado (no se mandan las interfaces que cambió el otro)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${uid(16)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modelo').fill('Modelo mío');
  await page.evaluate(async () => { const id = location.pathname.split('/').pop(); const e = await (await fetch(`/api/v1/devices/${id}`)).json(); await fetch(`/api/v1/devices/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, changes: { name: e.name, type: e.type, interfaces: e.interfaces.map((i: any) => ({ mac: i.mac, ipMode: i.ipMode, expectedIp: '192.0.2.123' })) } }) }); });
  await d.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Usar lo guardado' }).click();
  await d.getByLabel('Notas').fill('nota mía');
  const asks = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await asks).postDataJSON().changes.interfaces).toBeUndefined();
});

test('casa: alguien fuera que nunca se vio no lleva «fuera» desde 1970', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/');
  await home.sim({ summary: { presence: [{ device: uid(40), name: 'Teléfono sin ver', atHome: false, floor: null, where: '', view: null }] } });
  const li = page.locator('li.line', { hasText: 'Teléfono sin ver' });
  await expect(li).toContainText('fuera, nunca visto');
  await expect(li).not.toContainText(/años|\d{3,} d/);
});

test('máquina del tiempo: sin foto, «Puertos arriba» es «—»; si la foto falla, no queda la anterior bajo la fecha nueva', async ({ page, home }) => {
  let failure = false;
  await page.route('**/operations/snapshot?*', async (r) => (failure ? r.fulfill({ status: 500, json: { code: 'internal', message: 'No se pudo leer ese momento' } }) : r.continue()));
  await login(page, home);
  await go(page, home, '/operations/timeline');
  const up = page.locator('.clock dt', { hasText: 'Puertos arriba' }).locator('+ dd .viewer-only');
  await expect(page.locator('.two')).toBeVisible();
  failure = true;
  await page.getByRole('button', { name: '−1 h' }).click();
  await expect(page.getByText('No se pudo leer ese momento')).toBeVisible();
  await expect(page.locator('.two')).toHaveCount(0);
  await expect(up).toHaveText('—');
});

test('pared: una cámara que se cae en vivo deja de contar como «viendo»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/wall');
  const footer = page.locator('.footer');
  await expect(footer).toContainText(/(\d+) de (\d+) cámaras viendo/);
  const before = Number(/(\d+) de/.exec((await footer.textContent())!)![1]);
  await home.sim({ event: 'state', data: { device: uid(14), state: 'down', since: new Date().toISOString() } });
  await expect(footer).toContainText(`${before - 1} de`);
});

test('la casa que llega tarde no remonta la app: el PIN a medias y lo escrito se quedan', async ({ page, home }) => {
  await home.sim({ silence: true });
  let loose = () => {};
  const wait = new Promise<void>((ok) => (loose = ok));
  await page.route('**/api/v1/home/layout', async (r) => { await wait; await r.continue(); });
  await login(page, home);
  await page.goto(`${home.base}/network/switch`);
  await page.locator('h1').first().waitFor({ timeout: 10_000 }); // gets in without the house at 4 s
  await page.getByRole('button', { name: /Gi0\/6:/ }).click();
  await page.getByRole('button', { name: 'Configs', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Descripción' }).first().click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Descripción').fill('escrito a medias');
  await d.getByLabel('PIN').fill('12');
  loose();
  await page.waitForResponse('**/api/v1/home/layout');
  await page.waitForTimeout(1500);
  await expect(d.getByLabel('Descripción')).toHaveValue('escrito a medias');
  await expect(d.getByLabel('PIN')).toHaveValue('12');
});

test('vivo: una conexión que abre y cierra no reintenta cada segundo; el 429 dice su motivo; al entrar, /casa va una vez', async ({ page, home }) => {
  await home.sim({ silence: true });
  const homes: string[] = [];
  page.on('request', (r) => { if (new URL(r.url()).pathname === '/api/v1/home') homes.push(r.url()); });
  await login(page, home);
  await go(page, home, '/');
  await page.waitForTimeout(1500);
  expect(homes).toHaveLength(1);

  let n = 0;
  await page.route('**/api/v1/events', (r) => { n++; return r.fulfill({ status: 200, contentType: 'text/event-stream', body: '' }); });
  await go(page, home, '/network');
  await page.waitForTimeout(6000);
  expect(n).toBeLessThanOrEqual(4); // 1 s, 2 s, 4 s… and not six or more

  await page.unroute('**/api/v1/events');
  await page.route('**/api/v1/events', (r) => r.fulfill({ status: 429, json: { code: 'demasiadas', message: 'Hay demasiadas pantallas conectadas' } }));
  await go(page, home, '/network/switch');
  await expect(page.getByText('Hay demasiadas pantallas conectadas')).toBeVisible({ timeout: 10_000 });
});

test('paleta en inglés: sin escribir no salen las vistas, igual que en español', async ({ page, home }) => {
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/');
  await page.keyboard.press('Control+k');
  await expect(page.getByRole('option').first()).toBeVisible();
  await expect(page.getByRole('option').filter({ hasText: '·' })).toHaveCount(0);
});

test('aparatos en inglés: la luz de la impresora dice «Light on/off», no «Light encendida»', async ({ page, home }) => {
  await login(page, home, 'viewer', { language: 'en' });
  await go(page, home, '/devices/connectors');
  await expect(page.locator('.chip', { hasText: /^\s*Light (on|off)\s*$/ })).toBeVisible();
});

test('detalle de puerto: «cambió hace» cuenta desde la lectura; sin la salida medida no hay «total»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/network/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, read: new Date(Date.now() - 3 * 3600e3).toISOString(), ports: x.ports.map((p: any) => (p.port === 'Gi0/6' ? { ...p, changedAgoS: 60, inBps: 5000, outBps: null } : p)) } }); });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/6:/ }).click();
  const state = page.locator('dt', { hasText: /^Estado$/ }).locator('+ dd').first();
  await expect(state).toContainText('cambió');
  await expect(state).not.toContainText(/hace (1 min|un minuto)/);
  await expect(page.getByText(/en total/)).toHaveCount(0);
});

test('cámara sin ángulo conocido: no se dibuja hacia dónde mira', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/cameras', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((c: any, i: number) => (i === 0 && c.location ? { ...c, location: { ...c.location, angle: null } } : c)) }); });
  await login(page, home);
  await go(page, home, '/cameras');
  const first = page.locator('.frame').first();
  await expect(first.locator('.floorPlan')).toHaveCount(1);
  await expect(first.locator('.cone')).toHaveCount(0);
  await expect(page.locator('.frame').nth(1).locator('.cone')).toHaveCount(1);
});

test('editor: si un enlace falla al guardar, el segundo intento no choca contra uno mismo', async ({ page, home }) => {
  await home.sim({ silence: true });
  let failure = true;
  await page.route('**/api/v1/network/links', (r) => (r.request().method() === 'POST' && failure ? (failure = false, r.fulfill({ status: 500, json: { code: 'internal', message: 'Se cortó a la mitad' } })) : r.continue()));
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const node = (n: number) => page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`);
  await node(12).hover();
  const s = (await node(12).locator('.svelte-flow__handle-bottom').boundingBox())!, t = (await node(13).locator('.svelte-flow__handle-top').boundingBox())!;
  await page.mouse.move(s.x + 4, s.y + 4);
  await page.mouse.down();
  await page.mouse.move(t.x + 2, t.y + 2, { steps: 6 });
  await page.mouse.move(t.x + 4, t.y + 4, { steps: 3 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Se cortó a la mitad')).toBeVisible();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await expect(page.getByText('Alguien guardó', { exact: false })).toHaveCount(0);
});

test('programar: el PIN dice el valor; en otra zona la hora dice cuál', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await f.getByLabel('Qué hace').selectOption('description');
  await f.getByRole('textbox', { name: /^Descripción/ }).fill('Consola sala');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await f.getByRole('button', { name: 'Programar' }).click();
  await expect(page.getByRole('dialog')).toContainText('Consola sala');
  await page.getByRole('dialog').getByRole('button', { name: 'Cancelar' }).click();

  await page.route('**/api/v1/scheduledChanges', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, timezone: 'Asia/Tokyo', data: x.data.map((p: any) => ({ ...p, timezone: 'Asia/Tokyo' })) } }); });
  await go(page, home, '/network/scheduled-changes');
  await expect(page.getByRole('region', { name: 'Próximos' }).locator('.head span').first()).toContainText(/GMT\+9|JST/);
});

test('respaldos: abrir una dirección con «ahora» no le pide la configuración al switch; con respaldos guardados, sí compara', async ({ page, home }) => {
  const requested: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/compare')) requested.push(r.url()); });
  await login(page, home);
  await go(page, home, '/operations/backups?device=switch&a=20261129-120003&b=now');
  await page.waitForTimeout(1500);
  expect(requested).toHaveLength(0);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  await expect.poll(() => requested.length).toBe(1);
});

test('plantilla: si no se leyó la VLAN de hoy, dice que propone la primera', async ({ page, home }) => {
  await page.route('**/templates*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, templates: x.templates.map((p: any) => ({ ...p, fields: p.fields.map((c: any) => (c.id === 'vlan' ? { ...c, today: null } : c)) })) } }); });
  await login(page, home);
  await go(page, home, '/network/switch/template?port=Gi0%2F16&template=pc');
  await expect(page.getByText(/No se leyó la VLAN de hoy: se propone la \d+/)).toBeVisible();
});

test('en inglés: el puerto de la máquina del tiempo dice «up», y quitar una interfaz nueva dice «new»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/operations/timeline');
  await page.locator('.two').waitFor();
  await page.locator('button.port.up').first().click();
  await expect(page.locator('.pt')).toContainText('up, in');
  await expect(page.locator('.pt')).not.toContainText(/arriba|abajo|apagado/);
  await go(page, home, `/devices/${uid(16)}`);
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByRole('button', { name: /Add interface/ }).click();
  await expect(page.getByRole('button', { name: 'Remove interface new' })).toBeVisible();
});

test('alta: el resumen dice la vigilancia con su nombre, no «ping»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/pending');
  await page.getByRole('link', { name: 'Dar de alta' }).last().click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Nombre').fill('Algo nuevo');
  await page.getByLabel('Tipo').selectOption('camera');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.floorPlan svg[role=img]').click({ position: { x: 300, y: 80 } });
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.locator('dt', { hasText: 'Vigilancia' }).locator('+ dd')).toHaveText(/^Ping/);
});

test('comparación angosta: lo quitado y lo agregado llevan su signo, no solo color', async ({ page, home }) => {
  const rows = [{ t: 'same', a: 'hostname SW', b: 'hostname SW', na: 1, nb: 1 }, { t: 'remove', a: 'vlan 99', b: null, na: 2, nb: null }, { t: 'add', a: null, b: 'vlan 20', na: null, nb: 2 }, { t: 'change', a: ' vlan 1', b: ' vlan 2', na: 3, nb: 3 }];
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', rows, account: { same: 1, changes: 1, removes: 1, adds: 1 } } }));
  await page.setViewportSize({ width: 400, height: 800 });
  await login(page, home);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  const sign = (sel: string) => page.locator(sel).first().evaluate((e) => getComputedStyle(e, '::after').content);
  await page.locator('.r.remove.narrow').first().waitFor();
  expect(await sign('.r.remove.narrow .na')).toContain('−');
  expect(await sign('.r.add.narrow .nb')).toContain('+');
  expect(await sign('.r.change.narrow .na')).toContain('−');
  expect(await sign('.r.change.narrow .nb')).toContain('+');
});

test('máquina del tiempo: a los incidentes del riel se llega con teclado y lector', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/timeline');
  const inc = page.getByRole('group', { name: 'Incidentes' }).getByRole('button');
  await expect(inc.first()).toBeVisible();
  const before = await page.locator('.when').textContent();
  await inc.first().focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('.when')).not.toHaveText(before!);
});

test('reporte: el valor de cada día está para el lector, no solo en el «title»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/report?month=2026-11');
  const t = page.getByRole('table', { name: 'Bajada por día' });
  await expect(t.getByRole('row').first()).toContainText(/GB|no se midió/);
  expect(await t.getByRole('row').count()).toBeGreaterThan(20);
});

test('respaldos: cada botón de la tabla dice de qué respaldo es', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/backups');
  const names = await page.getByRole('button', { name: /^Descargar/ }).evaluateAll((l) => l.map((b) => b.getAttribute('aria-label')));
  expect(names.length).toBeGreaterThan(1);
  expect(new Set(names).size).toBe(names.length);
});

test('objetivos de al menos 24 px: los pasos del alta en teléfono y el puerto de la tabla del switch', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/switch');
  const height = (l: import('@playwright/test').Locator) => l.evaluate((e) => e.getBoundingClientRect().height);
  expect(await height(page.locator('td.main .link').first())).toBeGreaterThanOrEqual(24);
  await page.setViewportSize({ width: 380, height: 800 });
  await go(page, home, '/devices/new');
  expect(await height(page.locator('.steps button').nth(1))).toBeGreaterThanOrEqual(24);
});

test('video: al soltar la cámara se llama load() para liberar lo cargado', async ({ page, home }) => {
  await page.addInitScript(() => { const or = HTMLMediaElement.prototype.load; (window as any).loads = 0; HTMLMediaElement.prototype.load = function () { (window as any).loads++; return or.call(this); }; });
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/cameras');
  await page.locator('.mosaic button.touches').first().click();
  await page.locator('video').last().waitFor({ state: 'attached' });
  await page.waitForTimeout(800);
  await page.getByRole('button', { name: 'Cerrar', exact: true }).click();
  await expect.poll(() => page.evaluate(() => (window as any).loads)).toBeGreaterThan(0);
});

test('Proveedor: con todo en cero, «el más alto» no es un 1 inventado', async ({ page, home }) => {
  await page.route('**/api/v1/operations/provider', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, days: x.days.map((d: any) => ({ ...d, noInternet: 0, byProvider: 0, atHome: 0 })) } }); });
  await login(page, home);
  await go(page, home, '/operations/provider');
  const law = page.locator('.law');
  await expect(law).toContainText('El más alto:');
  await expect(law).toContainText('El más alto: 0 min');
});

test('vivo: el motivo del 429 llega en el idioma de quien mira', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/events', (r) => r.fulfill({ status: 429, json: { code: 'pantallas', message: 'Hay demasiadas pantallas abiertas', requestId: '-', texts: { message: { key: 'error.session.screens', data: {} } } } }));
  await page.addInitScript(() => localStorage.setItem('tonatiuh.language', 'en')); // an English user already has it saved on opening
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/network');
  await expect(page.getByText('Too many displays are open')).toBeVisible({ timeout: 10_000 });
});

test('editor: si un enlace falla y además no se puede releer el diagrama, el segundo intento tampoco choca contra uno mismo', async ({ page, home }) => {
  await home.sim({ silence: true });
  let failure = 0;
  await page.route('**/api/v1/network/links', (r) => (r.request().method() === 'POST' && failure === 0 ? (failure = 1, r.fulfill({ status: 500, json: { code: 'internal', message: 'Se cortó a la mitad' } })) : r.continue()));
  await page.route('**/api/v1/network/diagrams/main', (r) => (r.request().method() === 'GET' && failure === 1 ? (failure = 2, r.fulfill({ status: 503, json: { code: 'internal', message: 'No contesta' } })) : r.continue()));
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const node = (n: number) => page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`);
  await node(12).hover();
  const s = (await node(12).locator('.svelte-flow__handle-bottom').boundingBox())!, t = (await node(13).locator('.svelte-flow__handle-top').boundingBox())!;
  await page.mouse.move(s.x + 4, s.y + 4);
  await page.mouse.down();
  await page.mouse.move(t.x + 2, t.y + 2, { steps: 6 });
  await page.mouse.move(t.x + 4, t.y + 4, { steps: 3 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Se cortó a la mitad')).toBeVisible();
  expect(failure).toBe(2);
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await expect(page.getByText('Alguien guardó', { exact: false })).toHaveCount(0);
});

test('cómo ha salido una programada: en otra zona la hora dice cuál', async ({ page, home }) => {
  await page.route('**/api/v1/scheduledChanges', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, timezone: 'Asia/Tokyo', data: x.data.map((p: any) => ({ ...p, timezone: 'Asia/Tokyo' })) } }); });
  await login(page, home);
  await go(page, home, '/network/scheduled-changes');
  const li = page.locator('li', { hasText: 'Cortar PoE en Gi0/9' }).first();
  await li.getByText('Cómo ha salido').click();
  await expect(li.locator('time').first()).toContainText(/GMT\+9|JST/);
});

test('Wi-Fi: sin elegir punto, los descartes son del que más tiene, no del que se llame «sala»', async ({ page, home }) => {
  await page.route('**/api/v1/network/wifi/aps', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((a: any, i: number) => (i === 0 ? { ...a, name: 'AP Sala' } : a)) }); });
  await page.route('**/api/v1/network/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, ports: x.ports.map((p: any) => ({ ...p, discards: p.port === 'Gi0/10' ? 900 : 1, neighbor: p.neighbor?.name === 'AP Norte' ? { ...p.neighbor, name: 'AP Sala' } : p.neighbor })) } }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(page.getByText(/Descartes por hora de AP Centro, Gi0\/10/)).toBeVisible();
});

test('por aprobar: ponerle la MAC a un equipo con contraseña de video avisa que pasa a «falta»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/devices?*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, data: x.data.map((e: any) => (e.id === uid(22) ? { ...e, streams: [{ type: 'rtsp', channel: null, secret: 'set', path: '/stream1' }] } : e)) } }); });
  await page.route('**/api/v1/devices/pending', async (r) => { if (r.request().method() !== 'GET') return r.fallback(); const x = await (await r.fetch()).json(); await r.fulfill({ json: [{ ...x[0], macChangedFrom: uid(22) }, ...x.slice(1)] }); });
  await login(page, home);
  await go(page, home, '/devices/pending');
  await page.locator('li', { hasText: '00:00:5e:00:53:5a' }).first().getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await expect(page.getByRole('dialog')).toContainText('sin PIN pasa a «falta»');
});

test('pared: un canal sin imagen de un DVR en «ok» no cuenta como «viendo»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/cameras', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((c: any, i: number) => ({ ...c, state: i === 0 ? 'down' : 'ok' })) }); });
  await login(page, home);
  await go(page, home, '/wall');
  const footer = page.locator('.footer');
  await expect(footer).toContainText(/(\d+) de (\d+) cámaras viendo/);
  const [, v, t] = /(\d+) de (\d+) cámaras viendo/.exec((await footer.textContent())!)!;
  const first = await page.evaluate(async () => (await (await fetch('/api/v1/cameras')).json())[0].device);
  await home.sim({ event: 'state', data: { device: first, state: 'ok', since: new Date().toISOString() } });
  await page.waitForTimeout(500);
  await expect(footer).toContainText(`${v} de ${t} cámaras viendo`);
  expect(Number(v)).toBe(Number(t) - 1);
});

test('editor tras un 409: el enlace que agregó el otro se enseña y «Poner lo mío encima» no lo borra', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network');
  const node = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`);
  await node.waitFor();
  await page.waitForTimeout(600);
  const a = (await node.boundingBox())!;
  await page.mouse.move(a.x + 60, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(a.x + 10, a.y + 190, { steps: 10 });
  await page.mouse.up();
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  const own = await page.evaluate(async ([x, y]) => {
    const d = await (await fetch('/api/v1/network/diagrams/main')).json();
    await fetch('/api/v1/network/diagrams/main', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: d.revision, groups: d.groups, nodes: d.nodes }) });
    return (await (await fetch('/api/v1/network/links', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ a: { device: x, port: null }, b: { device: y, port: null }, type: 'logical' }) })).json()).id;
  }, [uid(14), uid(15)]);
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  const d = page.getByRole('dialog', { name: 'Alguien guardó antes que tú' });
  await expect(d.getByRole('row').filter({ hasText: /Enlace Cámara Entrada – Cámara Cochera/ })).toBeVisible();
  await d.getByRole('button', { name: /Poner lo mío encima/ }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  const final = await page.evaluate(async () => (await fetch('/api/v1/network/diagrams/main')).json());
  expect(final.links.map((l: any) => l.id)).toContain(own);
});

test('la casa que llega tarde tampoco borra lo escrito en un campo que ya no tiene el foco', async ({ page, home }) => {
  await home.sim({ silence: true });
  let loose = () => {};
  const wait = new Promise<void>((ok) => (loose = ok));
  await page.route('**/api/v1/home/layout', async (r) => { await wait; await r.continue(); });
  await login(page, home);
  await page.goto(`${home.base}/devices`);
  await page.locator('h1').first().waitFor({ timeout: 10_000 });
  const search = page.getByLabel('Buscar equipo');
  await search.fill('escrito a medias');
  await page.locator('h1').first().click(); // the field no longer has focus
  loose();
  await page.waitForResponse('**/api/v1/home/layout');
  await page.waitForTimeout(2500);
  await expect(search).toHaveValue('escrito a medias');
});
