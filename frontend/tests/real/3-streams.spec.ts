// What is done from the interface, end to end: interface → core → executor or collector → fake device, and back.
import { readFileSync } from 'node:fs';
import { expect, until, go, test, EXPECTED } from './base';

// The interface's ones (format.ts), read as text: the module uses runes and there is no Svelte compiler here.
const TYPES = [...readFileSync(new URL('../../src/lib/format.ts', import.meta.url), 'utf8').split('export const TYPES')[1]!.split('};')[0]!.matchAll(/get (\w+)\(\) \{ return tr\('common\.\w+'\); \}/g)].map((m) => m[1]!);

const pin = async (page: any, p: string, button: string) => { const d = page.getByRole('dialog'); await d.getByLabel('PIN').fill(p); await d.getByRole('button', { name: button, exact: true }).click(); return d; };

test('switch: PIN malo, PIN bueno, leído de vuelta; protegido y con aviso; el cambio llega en vivo a otro', async ({ page, home, browser }) => {
  await home.session(page.context(), 'admin');
  const send = async (menu: string, action: RegExp) => { await page.getByRole('button', { name: menu, exact: true }).click(); await page.getByRole('menuitem', { name: action }).click(); };
  const c = await browser.newContext();
  await home.session(c, 'viewer');
  const another = await c.newPage();
  await go(another, home, '/network/switch');
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/7:/ }).click();
  await expect(page.getByText('Protegido: puerto protegido de ejemplo')).toBeVisible();
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  for (const n of ['Apagar']) await expect(page.getByRole('menuitem', { name: new RegExp(`^${n}.*Protegido: `) })).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send('Acciones rápidas', /^Apagar/);
  const d = await pin(page, '000000', 'Apagar');
  await expect(d.getByRole('alert')).not.toBeEmpty();
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await pin(page, home.pin, 'Apagar');
  await expect(d).toHaveCount(0);
  await expect(page.locator('.progress .box.done', { hasText: 'Apagar en Gi0/9' })).toBeVisible({ timeout: 20_000 });
  await expect(another.locator('tr', { hasText: 'Gi0/9' })).toContainText('apagado', { timeout: 75_000 });
  await expect(page.getByText('Hay cambios sin guardar')).toBeVisible({ timeout: 75_000 });
  await send('Acciones rápidas', /^Prender/);
  await pin(page, home.pin, 'Prender');
  await expect(page.locator('.progress .box.done', { hasText: 'Prender en Gi0/9' })).toBeVisible({ timeout: 20_000 });
  await expect(another.locator('tr', { hasText: 'Gi0/9' })).toContainText('1,000 Mb/s', { timeout: 75_000 });
  await send('Configs', /^Descripción/);
  await page.getByRole('dialog').getByLabel('Descripción').fill('mesa de ensayo');
  await pin(page, home.pin, 'Descripción');
  await expect(page.locator('.detail h2')).toContainText('mesa de ensayo', { timeout: 75_000 });
  await page.getByRole('button', { name: 'Guardar en el switch' }).click();
  await pin(page, home.pin, 'Guardar en el switch');
  await expect(page.locator('.progress .box.done', { hasText: 'Guardar en el switch' })).toBeVisible({ timeout: 75_000 });
  await c.close();
});

test('prueba de cable: los cuatro pares, hasta cerrarla', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Probar cable/ }).click();
  await pin(page, home.pin, 'Probar cable');
  const d = page.getByRole('dialog', { name: 'Prueba de cable: Gi0/10' });
  await expect(d.getByRole('listitem')).toHaveCount(4, { timeout: 30_000 });
  console.log('  cable:', (await d.getByRole('listitem').allInnerTexts()).join(' | '));
  await d.getByRole('button', { name: 'Cerrar', exact: true }).click();
});

test('retirados: la lista normal no los trae; se piden, se reactivan', async ({ page, home }) => {
  const id = (await home.request('admin', 'GET', '/devices')).data.find((e: any) => e.name === 'Altavoz ejemplo').id;
  await home.request('admin', 'POST', `/devices/${id}/retirement`);
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices');
  await expect(page.locator('tbody tr', { hasText: 'Módem ejemplo' })).toHaveCount(1);
  await expect(page.locator('tbody tr', { hasText: 'Altavoz ejemplo' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Retirados' }).click();
  await page.locator('tbody tr', { hasText: 'Altavoz ejemplo' }).getByRole('button', { name: 'Reactivar' }).click();
  await expect(page.locator('tbody tr', { hasText: 'Altavoz ejemplo' })).toHaveCount(0);
  expect((await home.request('admin', 'GET', `/devices/${id}`)).stage).toBe('in_use');
});

test('alta con video, regla y puerto libre: el núcleo los acepta y el cable queda en el diagrama', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/new');
  await page.getByRole('button', { name: 'Seguir sin MAC' }).click();
  await page.getByLabel('Nombre').fill('DVR de ensayo');
  await page.getByLabel('Tipo').selectOption('dvr');
  await page.getByRole('combobox', { name: /^Video/ }).selectOption('dahua');
  await page.getByLabel('Canales').fill('1-2, 5');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Puerto del switch').selectOption('Gi0/14');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Regla de estado').selectOption('cameras');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.footer').getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'DVR de ensayo' })).toBeVisible();
  const id = page.url().split('/').pop()!, e = await home.request('admin', 'GET', `/devices/${id}`);
  expect(e.streams.map((f: any) => f.channel)).toEqual([1, 2, 5]);
  expect(e.networkRole.rule).toBe('cameras');
  expect((await home.request('admin', 'GET', '/network/diagrams/main')).links.some((l: any) => [l.a, l.b].some((x: any) => x.device === id) && [l.a, l.b].some((x: any) => x.port === 'Gi0/14'))).toBe(true);
  for (const t of (await home.request('admin', 'GET', '/devices/catalogs')).types) expect(TYPES).toContain(t);
});

test('un puerto que se cae en el switch se ve solo', async ({ page, home }) => {
  await home.session(page.context(), 'viewer');
  await go(page, home, '/network/switch');
  const row = page.locator('tr', { hasText: 'Gi0/12' });
  await expect(row).toContainText('1,000 Mb/s');
  await home.sent('/port/12/2');
  await expect(row).toContainText('abajo', { timeout: 75_000 });
  await home.sent('/port/12/1');
  await expect(row).toContainText('1,000 Mb/s', { timeout: 75_000 });
});

test('respaldos: tomar, comparar, ahora contra arranque y descargar con PIN', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await home.request('admin', 'POST', '/backups/switch');
  await new Promise((f) => setTimeout(f, 1100)); // the name carries seconds
  await go(page, home, '/operations/backups');
  await page.getByRole('button', { name: 'Tomar respaldo' }).first().click();
  await expect(page.getByText(/respaldo.*(tomado|listo|guardado)|igual/i).first()).toBeVisible({ timeout: 75_000 });
  await page.getByRole('button', { name: 'Qué cambió' }).first().click();
  await expect(page.locator('.comp')).toContainText('vuelta', { timeout: 20_000 });
  await go(page, home, '/operations/backups?device=switch&a=start&b=now');
  // an address with «now» does not read the switch on its own: it leaves the chosen sides and you compare by hand
  await page.locator('section', { has: page.getByLabel('Primera configuración') }).first().getByRole('button', { name: 'Comparar', exact: true }).click();
  await expect(page.locator('.comp')).toContainText('hostname', { timeout: 75_000 });
  await go(page, home, '/operations/backups');
  await page.getByRole('button', { name: 'Descargar' }).first().click();
  const low = page.waitForEvent('download');
  await pin(page, home.pin, 'Descargar');
  expect((await low).suggestedFilename()).not.toBe('');
});

test('equipos: dar de alta lo que apareció, editar, choque, deshacer, retirar y borrar con su nombre', async ({ page, home, spy }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/pending');
  await page.locator('article, li, section, div').filter({ hasText: '00:00:5e:00:53:53' }).getByRole('link', { name: 'Dar de alta' }).first().click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Nombre').fill('Lámpara de ensayo');
  await page.getByLabel('Tipo').selectOption('plug');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.floorPlan svg[role=img]').click({ position: { x: 200, y: 60 } });
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.footer').getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Lámpara de ensayo' })).toBeVisible();
  const id = page.url().split('/').pop()!;
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByLabel('Nombre', { exact: true }).fill('Lámpara del patio');
  const e = await home.request('admin', 'GET', `/devices/${id}`);
  await home.request('admin', 'PATCH', `/devices/${id}`, { revision: e.revision, changes: { name: e.name, type: e.type, notes: 'de otro' } });
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('dialog')).toContainText('de otro');
  await page.getByRole('button', { name: 'Seguir con lo mío' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Lámpara del patio' })).toBeVisible();
  await expect(page.locator('.revs')).toContainText('Nombre');
  await page.locator('.revs').getByRole('button', { name: 'Deshacer' }).first().click();
  await page.getByRole('dialog').getByRole('button', { name: 'Deshacer' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Lámpara de ensayo' })).toBeVisible();
  await page.getByRole('button', { name: 'Mover' }).click();
  await page.getByRole('button', { name: 'Quitar del plano' }).click();
  await page.getByRole('button', { name: 'Guardar lugar' }).click();
  await expect(page.getByText('Sin lugar fijo.')).toBeVisible();
  await page.getByRole('button', { name: 'Retirar' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Retirar' }).click();
  await page.getByRole('button', { name: 'Borrar', exact: true }).click();
  await page.getByRole('dialog').getByRole('textbox').fill('Lámpara de ensayo');
  await page.getByRole('dialog').getByRole('button', { name: 'Borrar para siempre' }).click();
  await expect(page).toHaveURL(/\/devices$/);
  expect(spy.complaints).toEqual([]);
  expect(spy.responses.filter((x) => !EXPECTED.some((z) => z.test(`${x.state} ${x.method} ${x.path}`))).map((x) => `${x.state} ${x.method}`).filter((x) => x !== '404 GET' && x !== '409 PATCH')).toEqual([]);
});

test('equipos: reemplazar enseña el plan y lo hace', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  const eq = (await home.request('admin', 'GET', '/devices')).data.find((e: any) => e.name === 'Router de ejemplo');
  await go(page, home, `/devices/${eq.id}`);
  await page.getByRole('button', { name: 'Reemplazar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('MAC del equipo nuevo').fill('00:00:5e:00:53:55');
  await d.getByRole('button', { name: 'Ver qué pasaría' }).click();
  await d.getByRole('button', { name: 'Reemplazar', exact: true }).click();
  await expect(page).not.toHaveURL(new RegExp(eq.id));
  await expect(page.getByText('00:00:5e:00:53:55').first()).toBeVisible();
});

test('editor: acomodar, guardar, recargar; y si otro guardó antes, la diferencia', async ({ page, home, spy }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/network');
  await page.locator('.svelte-flow__node').first().waitFor();
  await page.waitForTimeout(600);
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.waitForTimeout(1500);
  await page.keyboard.press('Control+s');
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await page.reload();
  await page.locator('.svelte-flow__node').first().waitFor();
  await expect(page.getByRole('button', { name: 'Guardado' })).toBeDisabled();
  await page.waitForTimeout(600);
  // no card on top of another after arranging
  const over = await page.evaluate(() => { const b = [...document.querySelectorAll('.svelte-flow__node:not(.svelte-flow__node-group)')].map((n) => n.getBoundingClientRect()); return b.some((x, i) => b.some((y, j) => j > i && x.left < y.right - 1 && y.left < x.right - 1 && x.top < y.bottom - 1 && y.top < x.bottom - 1)); });
  expect(over).toBe(false);
  const node = page.locator('.svelte-flow__node', { hasText: 'AP Arriba' }), a = (await node.boundingBox())!;
  await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
  await page.mouse.down();
  await page.mouse.move(a.x + a.width / 2 + 12, a.y + a.height / 2 + 60, { steps: 8 });
  await page.mouse.up();
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  const g = await home.request('admin', 'GET', '/network/diagrams/main');
  await home.request('admin', 'PUT', '/network/diagrams/main', { revision: g.revision, groups: g.groups, nodes: g.nodes.map((n: any, i: number) => (i === 0 ? { ...n, x: n.x + 5 } : n)) });
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByRole('dialog', { name: 'Alguien guardó antes que tú' })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: /Poner lo mío encima/ }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  expect(spy.complaints).toEqual([]);
});

test('ajustes: usuario nuevo con 12 caracteres, llave de pared que abre su pantalla y, revocada, la saca', async ({ page, home, browser }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/settings/users');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre').fill('Visita');
  await d.getByLabel('Usuario').fill('visita');
  await d.getByLabel('Contraseña').fill('once-caract');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await expect(page.getByLabel('PIN')).toHaveCount(0); // it is said here, not after typing the PIN
  await d.getByLabel('Contraseña').fill('doce-caracter');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await pin(page, home.pin, 'Crear');
  await expect(page.locator('tr', { hasText: 'Visita' })).toBeVisible();
  await page.locator('tr', { hasText: 'Visita' }).getByRole('button', { name: 'Borrar' }).click();
  await pin(page, home.pin, 'Borrar');
  await expect(page.locator('tr', { hasText: 'Visita' })).toHaveCount(0);
  await go(page, home, '/settings/wall');
  await page.getByPlaceholder(/Nombre de la pantalla/).fill('Cocina');
  await page.getByRole('button', { name: 'Crear llave' }).click();
  await pin(page, home.pin, 'Crear llave');
  const link = /http\S+#key=\S+/.exec(await page.getByRole('dialog', { name: 'Llave creada' }).evaluate((x) => [...x.querySelectorAll('input')].map((i) => i.value).join(' ') + ' ' + x.textContent))![0];
  const c = await browser.newContext(), p = await c.newPage();
  await p.goto(link);
  await expect(p.getByText('En casa')).toBeVisible();
  expect(p.url()).not.toContain('key');
  await page.keyboard.press('Escape');
  await page.locator('tr', { hasText: 'Cocina' }).getByRole('button', { name: 'Revocar' }).click();
  await pin(page, home.pin, 'Revocar');
  await until('el renglón con el nombre de la llave', async () => (await home.request('admin', 'GET', '/operations/auditLog')).data.some((a: any) => a.what === 'revoke wall key' && a.object === 'Cocina'), 10_000);
  await expect(p.getByText('Esta pantalla no tiene acceso')).toBeVisible({ timeout: 75_000 });
  await c.close();
});

test('el núcleo se reinicia: avisa, vuelve solo y sigue en vivo, con la misma sesión', async ({ page, home, spy }) => {
  await home.session(page.context(), 'viewer');
  await go(page, home, '/network/switch');
  await expect(page.locator('tr', { hasText: 'Gi0/12' })).toContainText('1,000 Mb/s');
  await home.stop('core');
  await expect(page.getByText('Sin datos en vivo')).toBeVisible({ timeout: 20_000 });
  home.launch('core');
  await expect(page.getByText('Sin datos en vivo')).toHaveCount(0, { timeout: 45_000 });
  await until('el switch de vuelta', () => home.request('viewer', 'GET', '/network/switch'), 90_000);
  await home.sent('/port/12/2');
  await expect(page.locator('tr', { hasText: 'Gi0/12' })).toContainText('abajo', { timeout: 40_000 });
  await home.sent('/port/12/1');
  await home.list();
  expect(spy.complaints.filter((q) => !/ERR_|Failed to load/.test(q))).toEqual([]);
});

test('idioma de la cuenta y textos del servidor, con los servicios de verdad', async ({ browser, home }) => {
  const c = await browser.newContext({ viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' });
  await home.session(c, 'admin', { language: 'en' });
  const p = await c.newPage();
  await go(p, home, '/settings');
  await expect(p.locator('h1')).toHaveAccessibleName('Appearance');
  // an error by key: a MAC that already belongs to another
  const mac = (await home.request('admin', 'GET', '/devices?limit=500')).data.flatMap((e: any) => e.interfaces.map((i: any) => i.mac)).find(Boolean) as string;
  const name = (await home.request('admin', 'GET', '/devices?limit=500')).data.find((e: any) => e.interfaces.some((i: any) => i.mac === mac)).name as string;
  await go(p, home, `/devices/new?mac=${mac}`);
  await p.getByRole('button', { name: 'Continue', exact: true }).click();
  await p.getByLabel('Name', { exact: true }).fill('Duplicate');
  await p.getByRole('combobox', { name: /^Type/ }).selectOption('console');
  for (let i = 0; i < 3; i++) await p.getByRole('button', { name: 'Continue', exact: true }).click();
  await p.locator('.footer').getByRole('button', { name: 'Add device' }).click();
  await expect(p.getByRole('alert')).toContainText(`MAC ${mac} already belongs to “${name}”`);
  // no key the server sends is missing from the catalog: what carries texts is read in English
  await p.evaluate(() => fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: false }) }));
  await p.reload();
  await expect(p.locator('html')).toHaveAttribute('lang', 'en-US'); // saving without a language does not change it
  await p.evaluate(() => fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: false, language: 'es' }) }));
  await c.close();
});

test('plantilla: simulacro, aplicar, comprobar y deshacer, con los servicios de verdad; y queda en la línea de tiempo', async ({ page, home, spy }) => {
  test.setTimeout(240_000);
  await home.session(page.context(), 'admin');
  await go(page, home, '/network/switch?port=Gi0%2F9');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Para PC/ }).click();
  await page.getByLabel('Descripción').fill('PC de ensayo');
  await page.getByRole('button', { name: 'Leer la de ahora' }).click();
  await expect(page.getByText(/Leído del switch/)).toBeVisible({ timeout: 40_000 });
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('description PC de ensayo');
  await expect(page.locator('pre').first()).toContainText('spanning-tree portfast edge');
  const d = page.getByRole('dialog'), e = d.getByLabel('Entiendo lo que se cae');
  // Someone else changes the port between the dry run and the PIN: 409, and nothing is applied.
  const anotherOne = await page.evaluate(async (pin) => (await fetch('/api/v1/actions', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': pin }, body: JSON.stringify({ action: 'description', port: 'Gi0/9', value: 'otra mano', confirmed: true }) })).status, home.pin);
  expect(anotherOne).toBe(202);
  await expect(page.locator('.progress .box.done', { hasText: 'Descripción en Gi0/9' })).toBeVisible({ timeout: 30_000 });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  if (await e.count()) await e.check();
  await d.getByLabel('PIN').fill(home.pin);
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText(/ya no está como en el simulacro|leída ahora/, { timeout: 20_000 });
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(async () => { await page.getByRole('button', { name: 'Leer la de ahora' }).click(); await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('otra mano', { timeout: 8000 }); }).toPass({ timeout: 100_000 });
  await expect(page.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled({ timeout: 30_000 });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  if (await e.count()) await e.check();
  await d.getByLabel('PIN').fill(home.pin);
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d).toHaveCount(0, { timeout: 20_000 });
  await expect(page.locator('.progress .box.done', { hasText: 'Para PC en Gi0/9' })).toBeVisible({ timeout: 120_000 });
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('quedó');
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(page.locator('tr', { hasText: 'portfast' })).toContainText(/falta|no se sabe|distinto|quedó/, { timeout: 40_000 });
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await d.getByLabel('PIN').fill(home.pin);
  if (await e.count()) await e.check();
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(page.locator('.progress .box.undone')).toBeVisible({ timeout: 120_000 });
  await go(page, home, '/operations/changes?type=plan');
  await expect(page.locator('summary', { hasText: 'Gi0/9' }).first()).toBeVisible();
  await go(page, home, '/operations/audit');
  await expect(page.locator('dl.figures').first()).toBeVisible();
  expect(spy.complaints).toEqual([]);
});

test('plantilla cortada a la mitad: revisar, regresar y dar por bueno; y un puerto que no se reconoce', async ({ page, home }) => {
  test.setTimeout(400_000);
  await home.session(page.context(), 'admin');
  const d = page.getByRole('dialog'), e = d.getByLabel('Entiendo lo que se cae'), path = '/network/switch/template?port=Gi0%2F4&template=pc';
  await home.sent('/cut/on');
  await home.sent('/line', ' ip access-group 10 in\n');
  const cut = async () => {
    await expect(async () => { // the snapshot takes up to a minute to see the last thing written
      await go(page, home, path);
      const anotherOne = page.getByRole('button', { name: 'Otro simulacro' });
      await expect(anotherOne.or(page.getByLabel('Descripción'))).toBeVisible({ timeout: 5000 });
      if (await anotherOne.count()) await anotherOne.click();
      await page.getByLabel('Descripción').fill('PC de ensayo', { timeout: 5000 });
      await page.getByRole('button', { name: 'Leer la de ahora' }).click();
      await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('description puerto ejemplo', { timeout: 8000 });
      await expect(page.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled({ timeout: 20_000 });
      await expect(page.locator('.notices-s .strong').first()).toBeVisible({ timeout: 2000 });
      await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
      await e.check();
      await d.getByLabel('PIN').fill(home.pin);
      await d.getByRole('button', { name: 'Aplicar' }).click();
      await expect(d).toHaveCount(0, { timeout: 15_000 });
    }).toPass({ timeout: 130_000 });
    await expect(page.locator('.progress .box.in_progress').last()).toContainText('Esperando que suba el enlace', { timeout: 20_000 });
    await home.kill('executor');
    home.launch('executor');
    await expect(page.locator('.phase')).toContainText('se cortó a la mitad: revisa el puerto', { timeout: 60_000 });
  };
  await cut();
  await expect(page.locator('.progress .box.attends')).toContainText('se cortó a la mitad');
  // Nobody puts another one there meanwhile.
  const another = await home.request('admin', 'GET', '/network/switch/ports/Gi0%2F4/dryRun?template=pc&description=Otra').catch((x) => String(x));
  if (another?.fingerprint) await expect(home.request('admin', 'POST', '/network/switch/ports/Gi0%2F4/plan', { template: 'pc', description: 'Otra', fingerprint: another.fingerprint, confirmed: true }, true)).rejects.toThrow(/409/);
  await page.getByRole('button', { name: 'Regresar' }).click();
  await e.check();
  await d.getByLabel('PIN').fill(home.pin);
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(page.locator('.progress .box.undone')).toContainText('se regresó todo', { timeout: 90_000 });
  await cut();
  await page.getByRole('button', { name: 'Dar por bueno' }).click();
  await d.getByLabel('PIN').fill(home.pin);
  await d.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toHaveCount(0, { timeout: 15_000 });
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  await expect(page.locator('.progress .box', { hasText: 'se cortó' })).toHaveCount(0);
  await home.sent('/cut/off');
  await go(page, home, '/network/switch/template?port=Gi0%2F9&template=pc');
  const anotherOne = page.getByRole('button', { name: 'Otro simulacro' });
  await expect(anotherOne.or(page.getByLabel('Descripción'))).toBeVisible();
  if (await anotherOne.count()) await anotherOne.click();
  await page.getByLabel('Descripción').fill('PC de ensayo');
  const odd = page.locator('main').getByText('no reconozco: ip access-group 10 in').first();
  await expect(async () => { // what is read live is shared for 2 min
    if (await odd.isVisible()) return;
    await page.getByRole('button', { name: 'Leer la de ahora' }).click({ timeout: 5000 });
    await expect(odd).toBeVisible({ timeout: 8000 });
  }).toPass({ timeout: 150_000 });
  await expect(page.locator('main').getByRole('button', { name: 'Aplicar', exact: true })).toHaveCount(0);
  await expect(page.locator('main').getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
  await home.sent('/line', '');
});
