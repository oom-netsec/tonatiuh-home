// Lo que se hace desde la interfaz, de punta a punta: interfaz → núcleo → ejecutor o recolector → aparato de mentira, y de vuelta.
import { readFileSync } from 'node:fs';
import { expect, hasta, ir, test, PREVISTAS } from './base';

// Los de la interfaz (formato.ts), leídos como texto: el módulo usa runas y aquí no hay compilador de Svelte.
const TIPOS = [...readFileSync(new URL('../../src/lib/formato.ts', import.meta.url), 'utf8').split('export const TIPOS')[1]!.split('};')[0]!.matchAll(/get (\w+)\(\) \{ return di\('comun\.\w+'\); \}/g)].map((m) => m[1]!);

const pin = async (page: any, p: string, boton: string) => { const d = page.getByRole('dialog'); await d.getByLabel('PIN').fill(p); await d.getByRole('button', { name: boton, exact: true }).click(); return d; };

test('switch: PIN malo, PIN bueno, leído de vuelta; protegido y con aviso; el cambio llega en vivo a otro', async ({ page, casa, browser }) => {
  await casa.sesion(page.context(), 'admin');
  const mandar = async (menu: string, accion: RegExp) => { await page.getByRole('button', { name: menu, exact: true }).click(); await page.getByRole('menuitem', { name: accion }).click(); };
  const c = await browser.newContext();
  await casa.sesion(c, 'lector');
  const otro = await c.newPage();
  await ir(otro, casa, '/red/switch');
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/7:/ }).click();
  await expect(page.getByText('Protegido: puerto protegido de ejemplo')).toBeVisible();
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  for (const n of ['Apagar']) await expect(page.getByRole('menuitem', { name: new RegExp(`^${n}.*Protegido: `) })).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar('Acciones rápidas', /^Apagar/);
  const d = await pin(page, '000000', 'Apagar');
  await expect(d.getByRole('alert')).not.toBeEmpty();
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await pin(page, casa.pin, 'Apagar');
  await expect(d).toHaveCount(0);
  await expect(page.locator('.curso .caja.hecha', { hasText: 'Apagar en Gi0/9' })).toBeVisible({ timeout: 20_000 });
  await expect(otro.locator('tr', { hasText: 'Gi0/9' })).toContainText('apagado', { timeout: 75_000 });
  await expect(page.getByText('Hay cambios sin guardar')).toBeVisible({ timeout: 75_000 });
  await mandar('Acciones rápidas', /^Prender/);
  await pin(page, casa.pin, 'Prender');
  await expect(page.locator('.curso .caja.hecha', { hasText: 'Prender en Gi0/9' })).toBeVisible({ timeout: 20_000 });
  await expect(otro.locator('tr', { hasText: 'Gi0/9' })).toContainText('1,000 Mb/s', { timeout: 75_000 });
  await mandar('Configs', /^Descripción/);
  await page.getByRole('dialog').getByLabel('Descripción').fill('mesa de ensayo');
  await pin(page, casa.pin, 'Descripción');
  await expect(page.locator('.detalle h2')).toContainText('mesa de ensayo', { timeout: 75_000 });
  await page.getByRole('button', { name: 'Guardar en el switch' }).click();
  await pin(page, casa.pin, 'Guardar en el switch');
  await expect(page.locator('.curso .caja.hecha', { hasText: 'Guardar en el switch' })).toBeVisible({ timeout: 75_000 });
  await c.close();
});

test('prueba de cable: los cuatro pares, hasta cerrarla', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Probar cable/ }).click();
  await pin(page, casa.pin, 'Probar cable');
  const d = page.getByRole('dialog', { name: 'Prueba de cable: Gi0/10' });
  await expect(d.getByRole('listitem')).toHaveCount(4, { timeout: 30_000 });
  console.log('  cable:', (await d.getByRole('listitem').allInnerTexts()).join(' | '));
  await d.getByRole('button', { name: 'Cerrar', exact: true }).click();
});

test('retirados: la lista normal no los trae; se piden, se reactivan', async ({ page, casa }) => {
  const id = (await casa.pedir('admin', 'GET', '/equipos')).datos.find((e: any) => e.nombre === 'Altavoz ejemplo').id;
  await casa.pedir('admin', 'POST', `/equipos/${id}/retiro`);
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos');
  await expect(page.locator('tbody tr', { hasText: 'Módem ejemplo' })).toHaveCount(1);
  await expect(page.locator('tbody tr', { hasText: 'Altavoz ejemplo' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Retirados' }).click();
  await page.locator('tbody tr', { hasText: 'Altavoz ejemplo' }).getByRole('button', { name: 'Reactivar' }).click();
  await expect(page.locator('tbody tr', { hasText: 'Altavoz ejemplo' })).toHaveCount(0);
  expect((await casa.pedir('admin', 'GET', `/equipos/${id}`)).etapa).toBe('en_uso');
});

test('alta con video, regla y puerto libre: el núcleo los acepta y el cable queda en el diagrama', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/alta');
  await page.getByRole('button', { name: 'Seguir sin MAC' }).click();
  await page.getByLabel('Nombre').fill('DVR de ensayo');
  await page.getByLabel('Tipo').selectOption('dvr');
  await page.getByRole('combobox', { name: /^Video/ }).selectOption('dahua');
  await page.getByLabel('Canales').fill('1-2, 5');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Puerto del switch').selectOption('Gi0/14');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Regla de estado').selectOption('camaras');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.pie').getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'DVR de ensayo' })).toBeVisible();
  const id = page.url().split('/').pop()!, e = await casa.pedir('admin', 'GET', `/equipos/${id}`);
  expect(e.flujos.map((f: any) => f.canal)).toEqual([1, 2, 5]);
  expect(e.rolRed.regla).toBe('camaras');
  expect((await casa.pedir('admin', 'GET', '/red/diagramas/principal')).enlaces.some((l: any) => [l.a, l.b].some((x: any) => x.equipo === id) && [l.a, l.b].some((x: any) => x.puerto === 'Gi0/14'))).toBe(true);
  for (const t of (await casa.pedir('admin', 'GET', '/equipos/catalogos')).tipos) expect(TIPOS).toContain(t);
});

test('un puerto que se cae en el switch se ve solo', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/red/switch');
  const fila = page.locator('tr', { hasText: 'Gi0/12' });
  await expect(fila).toContainText('1,000 Mb/s');
  await casa.mando('/puerto/12/2');
  await expect(fila).toContainText('abajo', { timeout: 75_000 });
  await casa.mando('/puerto/12/1');
  await expect(fila).toContainText('1,000 Mb/s', { timeout: 75_000 });
});

test('respaldos: tomar, comparar, ahora contra arranque y descargar con PIN', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await casa.pedir('admin', 'POST', '/respaldos/switch');
  await new Promise((f) => setTimeout(f, 1100)); // el nombre lleva segundos
  await ir(page, casa, '/operacion/respaldos');
  await page.getByRole('button', { name: 'Tomar respaldo' }).first().click();
  await expect(page.getByText(/respaldo.*(tomado|listo|guardado)|igual/i).first()).toBeVisible({ timeout: 75_000 });
  await page.getByRole('button', { name: 'Qué cambió' }).first().click();
  await expect(page.locator('.comp')).toContainText('vuelta', { timeout: 20_000 });
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=arranque&b=ahora');
  // una dirección con «ahora» no lee el switch sola: deja los lados elegidos y se compara a mano
  await page.locator('section', { has: page.getByLabel('Primera configuración') }).first().getByRole('button', { name: 'Comparar', exact: true }).click();
  await expect(page.locator('.comp')).toContainText('hostname', { timeout: 75_000 });
  await ir(page, casa, '/operacion/respaldos');
  await page.getByRole('button', { name: 'Descargar' }).first().click();
  const baja = page.waitForEvent('download');
  await pin(page, casa.pin, 'Descargar');
  expect((await baja).suggestedFilename()).not.toBe('');
});

test('equipos: dar de alta lo que apareció, editar, choque, deshacer, retirar y borrar con su nombre', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/por-aprobar');
  await page.locator('article, li, section, div').filter({ hasText: '00:00:5e:00:53:53' }).getByRole('link', { name: 'Dar de alta' }).first().click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Nombre').fill('Lámpara de ensayo');
  await page.getByLabel('Tipo').selectOption('enchufe');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.plano svg[role=img]').click({ position: { x: 200, y: 60 } });
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.pie').getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Lámpara de ensayo' })).toBeVisible();
  const id = page.url().split('/').pop()!;
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByLabel('Nombre', { exact: true }).fill('Lámpara del patio');
  const e = await casa.pedir('admin', 'GET', `/equipos/${id}`);
  await casa.pedir('admin', 'PATCH', `/equipos/${id}`, { revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, notas: 'de otro' } });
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
  await expect(page).toHaveURL(/\/equipos$/);
  expect(espia.quejas).toEqual([]);
  expect(espia.respuestas.filter((x) => !PREVISTAS.some((z) => z.test(`${x.estado} ${x.metodo} ${x.ruta}`))).map((x) => `${x.estado} ${x.metodo}`).filter((x) => x !== '404 GET' && x !== '409 PATCH')).toEqual([]);
});

test('equipos: reemplazar enseña el plan y lo hace', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  const eq = (await casa.pedir('admin', 'GET', '/equipos')).datos.find((e: any) => e.nombre === 'Router de ejemplo');
  await ir(page, casa, `/equipos/${eq.id}`);
  await page.getByRole('button', { name: 'Reemplazar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('MAC del equipo nuevo').fill('00:00:5e:00:53:55');
  await d.getByRole('button', { name: 'Ver qué pasaría' }).click();
  await d.getByRole('button', { name: 'Reemplazar', exact: true }).click();
  await expect(page).not.toHaveURL(new RegExp(eq.id));
  await expect(page.getByText('00:00:5e:00:53:55').first()).toBeVisible();
});

test('editor: acomodar, guardar, recargar; y si otro guardó antes, la diferencia', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/red');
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
  // ninguna tarjeta encima de otra después de acomodar
  const encima = await page.evaluate(() => { const b = [...document.querySelectorAll('.svelte-flow__node:not(.svelte-flow__node-grupo)')].map((n) => n.getBoundingClientRect()); return b.some((x, i) => b.some((y, j) => j > i && x.left < y.right - 1 && y.left < x.right - 1 && x.top < y.bottom - 1 && y.top < x.bottom - 1)); });
  expect(encima).toBe(false);
  const nodo = page.locator('.svelte-flow__node', { hasText: 'AP Arriba' }), a = (await nodo.boundingBox())!;
  await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
  await page.mouse.down();
  await page.mouse.move(a.x + a.width / 2 + 12, a.y + a.height / 2 + 60, { steps: 8 });
  await page.mouse.up();
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  const g = await casa.pedir('admin', 'GET', '/red/diagramas/principal');
  await casa.pedir('admin', 'PUT', '/red/diagramas/principal', { revision: g.revision, grupos: g.grupos, nodos: g.nodos.map((n: any, i: number) => (i === 0 ? { ...n, x: n.x + 5 } : n)) });
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByRole('dialog', { name: 'Alguien guardó antes que tú' })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: /Poner lo mío encima/ }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  expect(espia.quejas).toEqual([]);
});

test('ajustes: usuario nuevo con 12 caracteres, llave de pared que abre su pantalla y, revocada, la saca', async ({ page, casa, browser }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/ajustes/usuarios');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre').fill('Visita');
  await d.getByLabel('Usuario').fill('visita');
  await d.getByLabel('Contraseña').fill('once-caract');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await expect(page.getByLabel('PIN')).toHaveCount(0); // se dice aquí, no después de escribir el PIN
  await d.getByLabel('Contraseña').fill('doce-caracter');
  await d.getByRole('button', { name: 'Seguir al PIN' }).click();
  await pin(page, casa.pin, 'Crear');
  await expect(page.locator('tr', { hasText: 'Visita' })).toBeVisible();
  await page.locator('tr', { hasText: 'Visita' }).getByRole('button', { name: 'Borrar' }).click();
  await pin(page, casa.pin, 'Borrar');
  await expect(page.locator('tr', { hasText: 'Visita' })).toHaveCount(0);
  await ir(page, casa, '/ajustes/pared');
  await page.getByPlaceholder(/Nombre de la pantalla/).fill('Cocina');
  await page.getByRole('button', { name: 'Crear llave' }).click();
  await pin(page, casa.pin, 'Crear llave');
  const liga = /http\S+#llave=\S+/.exec(await page.getByRole('dialog', { name: 'Llave creada' }).evaluate((x) => [...x.querySelectorAll('input')].map((i) => i.value).join(' ') + ' ' + x.textContent))![0];
  const c = await browser.newContext(), p = await c.newPage();
  await p.goto(liga);
  await expect(p.getByText('En casa')).toBeVisible();
  expect(p.url()).not.toContain('llave');
  await page.keyboard.press('Escape');
  await page.locator('tr', { hasText: 'Cocina' }).getByRole('button', { name: 'Revocar' }).click();
  await pin(page, casa.pin, 'Revocar');
  await hasta('el renglón con el nombre de la llave', async () => (await casa.pedir('admin', 'GET', '/operacion/bitacora')).datos.some((a: any) => a.que === 'revocar llave de pared' && a.objeto === 'Cocina'), 10_000);
  await expect(p.getByText('Esta pantalla no tiene acceso')).toBeVisible({ timeout: 75_000 });
  await c.close();
});

test('el núcleo se reinicia: avisa, vuelve solo y sigue en vivo, con la misma sesión', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/red/switch');
  await expect(page.locator('tr', { hasText: 'Gi0/12' })).toContainText('1,000 Mb/s');
  await casa.parar('nucleo');
  await expect(page.getByText('Sin datos en vivo')).toBeVisible({ timeout: 20_000 });
  casa.lanzar('nucleo');
  await expect(page.getByText('Sin datos en vivo')).toHaveCount(0, { timeout: 45_000 });
  await hasta('el switch de vuelta', () => casa.pedir('lector', 'GET', '/red/switch'), 90_000);
  await casa.mando('/puerto/12/2');
  await expect(page.locator('tr', { hasText: 'Gi0/12' })).toContainText('abajo', { timeout: 40_000 });
  await casa.mando('/puerto/12/1');
  await casa.lista();
  expect(espia.quejas.filter((q) => !/ERR_|Failed to load/.test(q))).toEqual([]);
});

test('idioma de la cuenta y textos del servidor, con los servicios de verdad', async ({ browser, casa }) => {
  const c = await browser.newContext({ viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' });
  await casa.sesion(c, 'admin', { idioma: 'en' });
  const p = await c.newPage();
  await ir(p, casa, '/ajustes');
  await expect(p.locator('h1')).toHaveAccessibleName('Appearance');
  // un error por clave: una MAC que ya es de otro
  const mac = (await casa.pedir('admin', 'GET', '/equipos?limite=500')).datos.flatMap((e: any) => e.interfaces.map((i: any) => i.mac)).find(Boolean) as string;
  const nombre = (await casa.pedir('admin', 'GET', '/equipos?limite=500')).datos.find((e: any) => e.interfaces.some((i: any) => i.mac === mac)).nombre as string;
  await ir(p, casa, `/equipos/alta?mac=${mac}`);
  await p.getByRole('button', { name: 'Continue', exact: true }).click();
  await p.getByLabel('Name', { exact: true }).fill('Duplicate');
  await p.getByRole('combobox', { name: /^Type/ }).selectOption('consola');
  for (let i = 0; i < 3; i++) await p.getByRole('button', { name: 'Continue', exact: true }).click();
  await p.locator('.pie').getByRole('button', { name: 'Add device' }).click();
  await expect(p.getByRole('alert')).toContainText(`MAC ${mac} already belongs to “${nombre}”`);
  // ninguna clave que mande el servidor falta en el catálogo: lo que trae textos se lee en inglés
  await p.evaluate(() => fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: 'oro', nivel: 'base', reducirMovimiento: false }) }));
  await p.reload();
  await expect(p.locator('html')).toHaveAttribute('lang', 'en-US'); // guardar sin idioma no lo cambia
  await p.evaluate(() => fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: 'oro', nivel: 'base', reducirMovimiento: false, idioma: 'es' }) }));
  await c.close();
});

test('plantilla: simulacro, aplicar, comprobar y deshacer, con los servicios de verdad; y queda en la línea de tiempo', async ({ page, casa, espia }) => {
  test.setTimeout(240_000);
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/red/switch?puerto=Gi0%2F9');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Para PC/ }).click();
  await page.getByLabel('Descripción').fill('PC de ensayo');
  await page.getByRole('button', { name: 'Leer la de ahora' }).click();
  await expect(page.getByText(/Leído del switch/)).toBeVisible({ timeout: 40_000 });
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('description PC de ensayo');
  await expect(page.locator('pre').first()).toContainText('spanning-tree portfast edge');
  const d = page.getByRole('dialog'), e = d.getByLabel('Entiendo lo que se cae');
  // Otro cambia el puerto entre el simulacro y el PIN: 409, y no se aplica nada.
  const otra = await page.evaluate(async (pin) => (await fetch('/api/v1/acciones', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': pin }, body: JSON.stringify({ accion: 'descripcion', puerto: 'Gi0/9', valor: 'otra mano', confirmado: true }) })).status, casa.pin);
  expect(otra).toBe(202);
  await expect(page.locator('.curso .caja.hecha', { hasText: 'Descripción en Gi0/9' })).toBeVisible({ timeout: 30_000 });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  if (await e.count()) await e.check();
  await d.getByLabel('PIN').fill(casa.pin);
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText(/ya no está como en el simulacro|leída ahora/, { timeout: 20_000 });
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(async () => { await page.getByRole('button', { name: 'Leer la de ahora' }).click(); await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('otra mano', { timeout: 8000 }); }).toPass({ timeout: 100_000 });
  await expect(page.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled({ timeout: 30_000 });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  if (await e.count()) await e.check();
  await d.getByLabel('PIN').fill(casa.pin);
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d).toHaveCount(0, { timeout: 20_000 });
  await expect(page.locator('.curso .caja.hecha', { hasText: 'Para PC en Gi0/9' })).toBeVisible({ timeout: 120_000 });
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('quedó');
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(page.locator('tr', { hasText: 'portfast' })).toContainText(/falta|no se sabe|distinto|quedó/, { timeout: 40_000 });
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await d.getByLabel('PIN').fill(casa.pin);
  if (await e.count()) await e.check();
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(page.locator('.curso .caja.deshecha')).toBeVisible({ timeout: 120_000 });
  await ir(page, casa, '/operacion/cambios?tipo=plan');
  await expect(page.locator('summary', { hasText: 'Gi0/9' }).first()).toBeVisible();
  await ir(page, casa, '/operacion/auditoria');
  await expect(page.locator('dl.cifras').first()).toBeVisible();
  expect(espia.quejas).toEqual([]);
});

test('plantilla cortada a la mitad: revisar, regresar y dar por bueno; y un puerto que no se reconoce', async ({ page, casa }) => {
  test.setTimeout(400_000);
  await casa.sesion(page.context(), 'admin');
  const d = page.getByRole('dialog'), e = d.getByLabel('Entiendo lo que se cae'), ruta = '/red/switch/plantilla?puerto=Gi0%2F4&plantilla=pc';
  await casa.mando('/corta/si');
  await casa.mando('/renglon', ' ip access-group 10 in\n');
  const cortado = async () => {
    await expect(async () => { // la foto tarda hasta un minuto en ver lo último que se escribió
      await ir(page, casa, ruta);
      const otra = page.getByRole('button', { name: 'Otro simulacro' });
      await expect(otra.or(page.getByLabel('Descripción'))).toBeVisible({ timeout: 5000 });
      if (await otra.count()) await otra.click();
      await page.getByLabel('Descripción').fill('PC de ensayo', { timeout: 5000 });
      await page.getByRole('button', { name: 'Leer la de ahora' }).click();
      await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('description puerto ejemplo', { timeout: 8000 });
      await expect(page.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled({ timeout: 20_000 });
      await expect(page.locator('.avisos-s .fuerte').first()).toBeVisible({ timeout: 2000 });
      await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
      await e.check();
      await d.getByLabel('PIN').fill(casa.pin);
      await d.getByRole('button', { name: 'Aplicar' }).click();
      await expect(d).toHaveCount(0, { timeout: 15_000 });
    }).toPass({ timeout: 130_000 });
    await expect(page.locator('.curso .caja.en_curso').last()).toContainText('Esperando que suba el enlace', { timeout: 20_000 });
    await casa.matar('ejecutor');
    casa.lanzar('ejecutor');
    await expect(page.locator('.fase')).toContainText('se cortó a la mitad: revisa el puerto', { timeout: 60_000 });
  };
  await cortado();
  await expect(page.locator('.curso .caja.atiende')).toContainText('se cortó a la mitad');
  // Nadie pone otro ahí mientras.
  const otro = await casa.pedir('admin', 'GET', '/red/switch/puertos/Gi0%2F4/simulacro?plantilla=pc&descripcion=Otra').catch((x) => String(x));
  if (otro?.huella) await expect(casa.pedir('admin', 'POST', '/red/switch/puertos/Gi0%2F4/plan', { plantilla: 'pc', descripcion: 'Otra', huella: otro.huella, confirmado: true }, true)).rejects.toThrow(/409/);
  await page.getByRole('button', { name: 'Regresar' }).click();
  await e.check();
  await d.getByLabel('PIN').fill(casa.pin);
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(page.locator('.curso .caja.deshecha')).toContainText('se regresó todo', { timeout: 90_000 });
  await cortado();
  await page.getByRole('button', { name: 'Dar por bueno' }).click();
  await d.getByLabel('PIN').fill(casa.pin);
  await d.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toHaveCount(0, { timeout: 15_000 });
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  await expect(page.locator('.curso .caja', { hasText: 'se cortó' })).toHaveCount(0);
  await casa.mando('/corta/no');
  await ir(page, casa, '/red/switch/plantilla?puerto=Gi0%2F9&plantilla=pc');
  const otra = page.getByRole('button', { name: 'Otro simulacro' });
  await expect(otra.or(page.getByLabel('Descripción'))).toBeVisible();
  if (await otra.count()) await otra.click();
  await page.getByLabel('Descripción').fill('PC de ensayo');
  const raro = page.locator('main').getByText('no reconozco: ip access-group 10 in').first();
  await expect(async () => { // lo leído en vivo se comparte 2 min
    if (await raro.isVisible()) return;
    await page.getByRole('button', { name: 'Leer la de ahora' }).click({ timeout: 5000 });
    await expect(raro).toBeVisible({ timeout: 8000 });
  }).toPass({ timeout: 150_000 });
  await expect(page.locator('main').getByRole('button', { name: 'Aplicar', exact: true })).toHaveCount(0);
  await expect(page.locator('main').getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
  await casa.mando('/renglon', '');
});
