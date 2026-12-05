// Auditoría de main ff42a98 (FRONTEND): lo no medido no se presenta como medición. Cada prueba falló antes de su cambio.
import { entrar, expect, ir, test, uid } from './base';

test('máquina del tiempo sin Wi-Fi cerca de ese momento: no son «0 clientes» ni «Nadie»', async ({ page, casa }) => {
  await page.route('**/operacion/foto?*', async (r) => { const d = await (await r.fetch()).json(); await r.fulfill({ json: { ...d, cuandoWifi: null, clientes: [] } }); });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tiempo');
  await expect(page.getByText('No hay datos de Wi-Fi cerca de ese momento.').first()).toBeVisible();
  const clientes = page.locator('.reloj dt', { hasText: 'Clientes' }).locator('+ dd');
  await expect(clientes.locator('.solo-lector')).not.toHaveText('0');
  await expect(page.getByText('Nadie.')).toHaveCount(0);
  await expect(page.getByRole('heading', { name: /0 clientes/ })).toHaveCount(0);
});

test('equipo tras un 409: «Seguir con lo mío» solo pone lo que toqué; el nombre, la vigilancia y las notas del otro se quedan y se enseñan como suyos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(16)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modelo').fill('Modelo mío');
  const suyo = await page.evaluate(async () => { const id = location.pathname.split('/').pop(); const e = await (await fetch(`/api/v1/equipos/${id}`)).json(); const vigilancia = { ...e.vigilancia, seApagaAProposito: !e.vigilancia.seApagaAProposito }; await fetch(`/api/v1/equipos/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, cambios: { nombre: 'Nombre del otro', tipo: e.tipo, vigilancia, notas: 'de otro' } }) }); return vigilancia; });
  await d.getByRole('button', { name: 'Guardar' }).click();
  const tabla = d.locator('table');
  await expect(tabla).toContainText('Vigilancia');
  await expect(tabla.locator('tr', { hasText: 'Nombre del otro' })).toContainText('sin tocar');
  await expect(tabla.locator('tr', { hasText: 'Modelo mío' })).toBeVisible();
  await d.getByRole('button', { name: 'Seguir con lo mío' }).click();
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Nombre del otro' })).toBeVisible();
  const final = await page.evaluate(async () => (await fetch(`/api/v1/equipos/${location.pathname.split('/').pop()}`)).json());
  expect(final.vigilancia).toEqual(suyo);
  expect(final.notas).toBe('de otro');
  expect(final.modelo).toBe('Modelo mío');
});

test('equipo tras un 409: con «Usar lo guardado», lo de base es lo guardado (no se mandan las interfaces que cambió el otro)', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(16)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modelo').fill('Modelo mío');
  await page.evaluate(async () => { const id = location.pathname.split('/').pop(); const e = await (await fetch(`/api/v1/equipos/${id}`)).json(); await fetch(`/api/v1/equipos/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, interfaces: e.interfaces.map((i: any) => ({ mac: i.mac, modoIp: i.modoIp, ipEsperada: '192.0.2.123' })) } }) }); });
  await d.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Usar lo guardado' }).click();
  await d.getByLabel('Notas').fill('nota mía');
  const pide = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await pide).postDataJSON().cambios.interfaces).toBeUndefined();
});

test('casa: alguien fuera que nunca se vio no lleva «fuera» desde 1970', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await casa.sim({ resumen: { presencia: [{ equipo: uid(40), nombre: 'Teléfono sin ver', enCasa: false, piso: null, donde: '', vista: null }] } });
  const li = page.locator('li.renglon', { hasText: 'Teléfono sin ver' });
  await expect(li).toContainText('fuera, nunca visto');
  await expect(li).not.toContainText(/años|\d{3,} d/);
});

test('máquina del tiempo: sin foto, «Puertos arriba» es «—»; si la foto falla, no queda la anterior bajo la fecha nueva', async ({ page, casa }) => {
  let falla = false;
  await page.route('**/operacion/foto?*', async (r) => (falla ? r.fulfill({ status: 500, json: { codigo: 'interno', mensaje: 'No se pudo leer ese momento' } }) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tiempo');
  const arriba = page.locator('.reloj dt', { hasText: 'Puertos arriba' }).locator('+ dd .solo-lector');
  await expect(page.locator('.dos')).toBeVisible();
  falla = true;
  await page.getByRole('button', { name: '−1 h' }).click();
  await expect(page.getByText('No se pudo leer ese momento')).toBeVisible();
  await expect(page.locator('.dos')).toHaveCount(0);
  await expect(arriba).toHaveText('—');
});

test('pared: una cámara que se cae en vivo deja de contar como «viendo»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/pared');
  const pie = page.locator('.pie');
  await expect(pie).toContainText(/(\d+) de (\d+) cámaras viendo/);
  const antes = Number(/(\d+) de/.exec((await pie.textContent())!)![1]);
  await casa.sim({ evento: 'estado', datos: { equipo: uid(14), estado: 'caido', desde: new Date().toISOString() } });
  await expect(pie).toContainText(`${antes - 1} de`);
});

test('la casa que llega tarde no remonta la app: el PIN a medias y lo escrito se quedan', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let suelta = () => {};
  const espera = new Promise<void>((ok) => (suelta = ok));
  await page.route('**/api/v1/casa/maqueta', async (r) => { await espera; await r.continue(); });
  await entrar(page, casa);
  await page.goto(`${casa.base}/red/switch`);
  await page.locator('h1').first().waitFor({ timeout: 10_000 }); // entra sin la casa a los 4 s
  await page.getByRole('button', { name: /Gi0\/6:/ }).click();
  await page.getByRole('button', { name: 'Configs', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Descripción' }).first().click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Descripción').fill('escrito a medias');
  await d.getByLabel('PIN').fill('12');
  suelta();
  await page.waitForResponse('**/api/v1/casa/maqueta');
  await page.waitForTimeout(1500);
  await expect(d.getByLabel('Descripción')).toHaveValue('escrito a medias');
  await expect(d.getByLabel('PIN')).toHaveValue('12');
});

test('vivo: una conexión que abre y cierra no reintenta cada segundo; el 429 dice su motivo; al entrar, /casa va una vez', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const casas: string[] = [];
  page.on('request', (r) => { if (new URL(r.url()).pathname === '/api/v1/casa') casas.push(r.url()); });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await page.waitForTimeout(1500);
  expect(casas).toHaveLength(1);

  let n = 0;
  await page.route('**/api/v1/eventos', (r) => { n++; return r.fulfill({ status: 200, contentType: 'text/event-stream', body: '' }); });
  await ir(page, casa, '/red');
  await page.waitForTimeout(6000);
  expect(n).toBeLessThanOrEqual(4); // 1 s, 2 s, 4 s… y no seis o más

  await page.unroute('**/api/v1/eventos');
  await page.route('**/api/v1/eventos', (r) => r.fulfill({ status: 429, json: { codigo: 'demasiadas', mensaje: 'Hay demasiadas pantallas conectadas' } }));
  await ir(page, casa, '/red/switch');
  await expect(page.getByText('Hay demasiadas pantallas conectadas')).toBeVisible({ timeout: 10_000 });
});

test('paleta en inglés: sin escribir no salen las vistas, igual que en español', async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/');
  await page.keyboard.press('Control+k');
  await expect(page.getByRole('option').first()).toBeVisible();
  await expect(page.getByRole('option').filter({ hasText: '·' })).toHaveCount(0);
});

test('aparatos en inglés: la luz de la impresora dice «Light on/off», no «Light encendida»', async ({ page, casa }) => {
  await entrar(page, casa, 'lector', { idioma: 'en' });
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.locator('.chip', { hasText: /^\s*Light (on|off)\s*$/ })).toBeVisible();
});

test('detalle de puerto: «cambió hace» cuenta desde la lectura; sin la salida medida no hay «total»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/red/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, leido: new Date(Date.now() - 3 * 3600e3).toISOString(), puertos: x.puertos.map((p: any) => (p.puerto === 'Gi0/6' ? { ...p, cambioHaceS: 60, entradaBps: 5000, salidaBps: null } : p)) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/6:/ }).click();
  const est = page.locator('dt', { hasText: /^Estado$/ }).locator('+ dd').first();
  await expect(est).toContainText('cambió');
  await expect(est).not.toContainText(/hace (1 min|un minuto)/);
  await expect(page.getByText(/en total/)).toHaveCount(0);
});

test('cámara sin ángulo conocido: no se dibuja hacia dónde mira', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/camaras', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((c: any, i: number) => (i === 0 && c.lugar ? { ...c, lugar: { ...c.lugar, angulo: null } } : c)) }); });
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  const primera = page.locator('.cuadro').first();
  await expect(primera.locator('.plano')).toHaveCount(1);
  await expect(primera.locator('.cono')).toHaveCount(0);
  await expect(page.locator('.cuadro').nth(1).locator('.cono')).toHaveCount(1);
});

test('editor: si un enlace falla al guardar, el segundo intento no choca contra uno mismo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let falla = true;
  await page.route('**/api/v1/red/enlaces', (r) => (r.request().method() === 'POST' && falla ? (falla = false, r.fulfill({ status: 500, json: { codigo: 'interno', mensaje: 'Se cortó a la mitad' } })) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const nodo = (n: number) => page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`);
  await nodo(12).hover();
  const s = (await nodo(12).locator('.svelte-flow__handle-bottom').boundingBox())!, t = (await nodo(13).locator('.svelte-flow__handle-top').boundingBox())!;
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

test('programar: el PIN dice el valor; en otra zona la hora dice cuál', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await f.getByLabel('Qué hace').selectOption('descripcion');
  await f.getByRole('textbox', { name: /^Descripción/ }).fill('Consola sala');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await f.getByRole('button', { name: 'Programar' }).click();
  await expect(page.getByRole('dialog')).toContainText('Consola sala');
  await page.getByRole('dialog').getByRole('button', { name: 'Cancelar' }).click();

  await page.route('**/api/v1/programadas', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, zona: 'Asia/Tokyo', datos: x.datos.map((p: any) => ({ ...p, zona: 'Asia/Tokyo' })) } }); });
  await ir(page, casa, '/red/programados');
  await expect(page.getByRole('region', { name: 'Próximos' }).locator('.cab span').first()).toContainText(/GMT\+9|JST/);
});

test('respaldos: abrir una dirección con «ahora» no le pide la configuración al switch; con respaldos guardados, sí compara', async ({ page, casa }) => {
  const pedidas: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/comparar')) pedidas.push(r.url()); });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261129-120003&b=ahora');
  await page.waitForTimeout(1500);
  expect(pedidas).toHaveLength(0);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  await expect.poll(() => pedidas.length).toBe(1);
});

test('plantilla: si no se leyó la VLAN de hoy, dice que propone la primera', async ({ page, casa }) => {
  await page.route('**/plantillas*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, plantillas: x.plantillas.map((p: any) => ({ ...p, campos: p.campos.map((c: any) => (c.id === 'vlan' ? { ...c, hoy: null } : c)) })) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch/plantilla?puerto=Gi0%2F16&plantilla=pc');
  await expect(page.getByText(/No se leyó la VLAN de hoy: se propone la \d+/)).toBeVisible();
});

test('en inglés: el puerto de la máquina del tiempo dice «up», y quitar una interfaz nueva dice «new»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/operacion/tiempo');
  await page.locator('.dos').waitFor();
  await page.locator('button.puerto.arriba').first().click();
  await expect(page.locator('.pto')).toContainText('up, in');
  await expect(page.locator('.pto')).not.toContainText(/arriba|abajo|apagado/);
  await ir(page, casa, `/equipos/${uid(16)}`);
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByRole('button', { name: /Add interface/ }).click();
  await expect(page.getByRole('button', { name: 'Remove interface new' })).toBeVisible();
});

test('alta: el resumen dice la vigilancia con su nombre, no «ping»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await page.getByRole('link', { name: 'Dar de alta' }).last().click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Nombre').fill('Algo nuevo');
  await page.getByLabel('Tipo').selectOption('camara');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.plano svg[role=img]').click({ position: { x: 300, y: 80 } });
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.locator('dt', { hasText: 'Vigilancia' }).locator('+ dd')).toHaveText(/^Ping/);
});

test('comparación angosta: lo quitado y lo agregado llevan su signo, no solo color', async ({ page, casa }) => {
  const filas = [{ t: 'igual', a: 'hostname SW', b: 'hostname SW', na: 1, nb: 1 }, { t: 'quita', a: 'vlan 99', b: null, na: 2, nb: null }, { t: 'agrega', a: null, b: 'vlan 20', na: null, nb: 2 }, { t: 'cambia', a: ' vlan 1', b: ' vlan 2', na: 3, nb: 3 }];
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', filas, cuenta: { igual: 1, cambia: 1, quita: 1, agrega: 1 } } }));
  await page.setViewportSize({ width: 400, height: 800 });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  const signo = (sel: string) => page.locator(sel).first().evaluate((e) => getComputedStyle(e, '::after').content);
  await page.locator('.r.quita.angosto').first().waitFor();
  expect(await signo('.r.quita.angosto .na')).toContain('−');
  expect(await signo('.r.agrega.angosto .nb')).toContain('+');
  expect(await signo('.r.cambia.angosto .na')).toContain('−');
  expect(await signo('.r.cambia.angosto .nb')).toContain('+');
});

test('máquina del tiempo: a los incidentes del riel se llega con teclado y lector', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tiempo');
  const inc = page.getByRole('group', { name: 'Incidentes' }).getByRole('button');
  await expect(inc.first()).toBeVisible();
  const antes = await page.locator('.cuando').textContent();
  await inc.first().focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('.cuando')).not.toHaveText(antes!);
});

test('reporte: el valor de cada día está para el lector, no solo en el «title»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/reporte?mes=2026-11');
  const t = page.getByRole('table', { name: 'Bajada por día' });
  await expect(t.getByRole('row').first()).toContainText(/GB|no se midió/);
  expect(await t.getByRole('row').count()).toBeGreaterThan(20);
});

test('respaldos: cada botón de la tabla dice de qué respaldo es', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  const nombres = await page.getByRole('button', { name: /^Descargar/ }).evaluateAll((l) => l.map((b) => b.getAttribute('aria-label')));
  expect(nombres.length).toBeGreaterThan(1);
  expect(new Set(nombres).size).toBe(nombres.length);
});

test('objetivos de al menos 24 px: los pasos del alta en teléfono y el puerto de la tabla del switch', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const alto = (l: import('@playwright/test').Locator) => l.evaluate((e) => e.getBoundingClientRect().height);
  expect(await alto(page.locator('td.principal .enlace').first())).toBeGreaterThanOrEqual(24);
  await page.setViewportSize({ width: 380, height: 800 });
  await ir(page, casa, '/equipos/alta');
  expect(await alto(page.locator('.pasos button').nth(1))).toBeGreaterThanOrEqual(24);
});

test('video: al soltar la cámara se llama load() para liberar lo cargado', async ({ page, casa }) => {
  await page.addInitScript(() => { const o = HTMLMediaElement.prototype.load; (window as any).cargas = 0; HTMLMediaElement.prototype.load = function () { (window as any).cargas++; return o.call(this); }; });
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  await page.locator('.mosaico button.toca').first().click();
  await page.locator('video').last().waitFor({ state: 'attached' });
  await page.waitForTimeout(800);
  await page.getByRole('button', { name: 'Cerrar', exact: true }).click();
  await expect.poll(() => page.evaluate(() => (window as any).cargas)).toBeGreaterThan(0);
});

test('Proveedor: con todo en cero, «el más alto» no es un 1 inventado', async ({ page, casa }) => {
  await page.route('**/api/v1/operacion/proveedor', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, dias: x.dias.map((d: any) => ({ ...d, sinInternet: 0, porProveedor: 0, enCasa: 0 })) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/proveedor');
  const ley = page.locator('.ley');
  await expect(ley).toContainText('El más alto:');
  await expect(ley).toContainText('El más alto: 0 min');
});

test('vivo: el motivo del 429 llega en el idioma de quien mira', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/eventos', (r) => r.fulfill({ status: 429, json: { codigo: 'pantallas', mensaje: 'Hay demasiadas pantallas abiertas', idPeticion: '-', textos: { mensaje: { clave: 'error.sesion.pantallas', datos: {} } } } }));
  await page.addInitScript(() => localStorage.setItem('tonatiuh.idioma', 'en')); // quien usa inglés ya lo tiene guardado al abrir
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/red');
  await expect(page.getByText('Too many displays are open')).toBeVisible({ timeout: 10_000 });
});

test('editor: si un enlace falla y además no se puede releer el diagrama, el segundo intento tampoco choca contra uno mismo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let falla = 0;
  await page.route('**/api/v1/red/enlaces', (r) => (r.request().method() === 'POST' && falla === 0 ? (falla = 1, r.fulfill({ status: 500, json: { codigo: 'interno', mensaje: 'Se cortó a la mitad' } })) : r.continue()));
  await page.route('**/api/v1/red/diagramas/principal', (r) => (r.request().method() === 'GET' && falla === 1 ? (falla = 2, r.fulfill({ status: 503, json: { codigo: 'interno', mensaje: 'No contesta' } })) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const nodo = (n: number) => page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`);
  await nodo(12).hover();
  const s = (await nodo(12).locator('.svelte-flow__handle-bottom').boundingBox())!, t = (await nodo(13).locator('.svelte-flow__handle-top').boundingBox())!;
  await page.mouse.move(s.x + 4, s.y + 4);
  await page.mouse.down();
  await page.mouse.move(t.x + 2, t.y + 2, { steps: 6 });
  await page.mouse.move(t.x + 4, t.y + 4, { steps: 3 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Se cortó a la mitad')).toBeVisible();
  expect(falla).toBe(2);
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await expect(page.getByText('Alguien guardó', { exact: false })).toHaveCount(0);
});

test('cómo ha salido una programada: en otra zona la hora dice cuál', async ({ page, casa }) => {
  await page.route('**/api/v1/programadas', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, zona: 'Asia/Tokyo', datos: x.datos.map((p: any) => ({ ...p, zona: 'Asia/Tokyo' })) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/programados');
  const li = page.locator('li', { hasText: 'Cortar PoE en Gi0/9' }).first();
  await li.getByText('Cómo ha salido').click();
  await expect(li.locator('time').first()).toContainText(/GMT\+9|JST/);
});

test('Wi-Fi: sin elegir punto, los descartes son del que más tiene, no del que se llame «sala»', async ({ page, casa }) => {
  await page.route('**/api/v1/red/wifi/aps', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((a: any, i: number) => (i === 0 ? { ...a, nombre: 'AP Sala' } : a)) }); });
  await page.route('**/api/v1/red/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, puertos: x.puertos.map((p: any) => ({ ...p, descartes: p.puerto === 'Gi0/10' ? 900 : 1, vecino: p.vecino?.nombre === 'AP Norte' ? { ...p.vecino, nombre: 'AP Sala' } : p.vecino })) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(page.getByText(/Descartes por hora de AP Centro, Gi0\/10/)).toBeVisible();
});

test('por aprobar: ponerle la MAC a un equipo con contraseña de video avisa que pasa a «falta»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/equipos?*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, datos: x.datos.map((e: any) => (e.id === uid(22) ? { ...e, flujos: [{ tipo: 'rtsp', canal: null, secreto: 'puesto', ruta: '/stream1' }] } : e)) } }); });
  await page.route('**/api/v1/equipos/por-aprobar', async (r) => { if (r.request().method() !== 'GET') return r.fallback(); const x = await (await r.fetch()).json(); await r.fulfill({ json: [{ ...x[0], macCambiadaDe: uid(22) }, ...x.slice(1)] }); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await page.locator('li', { hasText: '00:00:5e:00:53:5a' }).first().getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await expect(page.getByRole('dialog')).toContainText('sin PIN pasa a «falta»');
});

test('pared: un canal sin imagen de un DVR en «ok» no cuenta como «viendo»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/camaras', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((c: any, i: number) => ({ ...c, estado: i === 0 ? 'caido' : 'ok' })) }); });
  await entrar(page, casa);
  await ir(page, casa, '/pared');
  const pie = page.locator('.pie');
  await expect(pie).toContainText(/(\d+) de (\d+) cámaras viendo/);
  const [, v, t] = /(\d+) de (\d+) cámaras viendo/.exec((await pie.textContent())!)!;
  const primera = await page.evaluate(async () => (await (await fetch('/api/v1/camaras')).json())[0].equipo);
  await casa.sim({ evento: 'estado', datos: { equipo: primera, estado: 'ok', desde: new Date().toISOString() } });
  await page.waitForTimeout(500);
  await expect(pie).toContainText(`${v} de ${t} cámaras viendo`);
  expect(Number(v)).toBe(Number(t) - 1);
});

test('editor tras un 409: el enlace que agregó el otro se enseña y «Poner lo mío encima» no lo borra', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red');
  const nodo = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`);
  await nodo.waitFor();
  await page.waitForTimeout(600);
  const a = (await nodo.boundingBox())!;
  await page.mouse.move(a.x + 60, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(a.x + 10, a.y + 190, { steps: 10 });
  await page.mouse.up();
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  const suyo = await page.evaluate(async ([x, y]) => {
    const d = await (await fetch('/api/v1/red/diagramas/principal')).json();
    await fetch('/api/v1/red/diagramas/principal', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: d.revision, grupos: d.grupos, nodos: d.nodos }) });
    return (await (await fetch('/api/v1/red/enlaces', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ a: { equipo: x, puerto: null }, b: { equipo: y, puerto: null }, tipo: 'logico' }) })).json()).id;
  }, [uid(14), uid(15)]);
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  const d = page.getByRole('dialog', { name: 'Alguien guardó antes que tú' });
  await expect(d.getByRole('row').filter({ hasText: /Enlace Cámara Entrada – Cámara Cochera/ })).toBeVisible();
  await d.getByRole('button', { name: /Poner lo mío encima/ }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  const final = await page.evaluate(async () => (await fetch('/api/v1/red/diagramas/principal')).json());
  expect(final.enlaces.map((l: any) => l.id)).toContain(suyo);
});

test('la casa que llega tarde tampoco borra lo escrito en un campo que ya no tiene el foco', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let suelta = () => {};
  const espera = new Promise<void>((ok) => (suelta = ok));
  await page.route('**/api/v1/casa/maqueta', async (r) => { await espera; await r.continue(); });
  await entrar(page, casa);
  await page.goto(`${casa.base}/equipos`);
  await page.locator('h1').first().waitFor({ timeout: 10_000 });
  const buscar = page.getByLabel('Buscar equipo');
  await buscar.fill('escrito a medias');
  await page.locator('h1').first().click(); // el campo ya no tiene el foco
  suelta();
  await page.waitForResponse('**/api/v1/casa/maqueta');
  await page.waitForTimeout(2500);
  await expect(buscar).toHaveValue('escrito a medias');
});
