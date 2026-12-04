// Lo que hace cada quien, de punta a punta.
import { entrar, expect, ir, mandar, RUTAS, test, uid } from './base';

test('entrar: contraseña mala, luego buena; salir', async ({ page, casa }) => {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(casa.base);
  await page.getByLabel('Usuario').fill('admin');
  await page.getByLabel('Contraseña').fill('mala');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('alert')).toContainText('incorrectos');
  await expect(page.getByLabel('Contraseña')).toHaveValue('');
  await page.getByLabel('Contraseña').fill('buena');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('atención');
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('button', { name: 'Salir' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
});

test('lector: ve todo y no se le ofrece cambiar nada', async ({ page, casa }) => {
  test.setTimeout(120_000);
  await entrar(page, casa, 'lector');
  const escrituras: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/api/') && r.method() !== 'GET') escrituras.push(`${r.method()} ${r.url()}`); });
  const PROHIBIDO = /^(Editar|Reemplaza|Retirar|Borrar|Dar de alta|Guardar|Aprobar|Solo aprobar|Tomar respaldo|Subir|Descargar|Exportar$|Crear|Revocar|Apagar|Prender|Reiniciar|Cortar PoE|VLAN|Descripción|Probar cable|Acomodar|Agrupar|Poner|Deshacer|Mover|Cerrar sesión|Encender la luz)/;
  for (const r of RUTAS) {
    await ir(page, casa, r);
    await page.waitForTimeout(300);
    const textos = (await page.locator('main').getByRole('button').evaluateAll((l) => l.filter((x) => !x.closest('th')).map((x) => x.textContent ?? ''))) /* ordenar una columna (1.20) no cambia nada */.concat(await page.locator('main a.boton').allInnerTexts()).map((x) => x.trim()).filter((x) => PROHIBIDO.test(x));
    expect(textos, r).toEqual([]);
  }
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await expect(page.getByText('Últimas 24 horas')).toBeVisible();
  await expect(page.getByRole('button', { name: /Acciones rápidas|Configs|Reiniciar PoE/ })).toHaveCount(0);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  await expect(page.locator('.comp .cuenta')).toContainText('1 cambiada');
  expect(escrituras).toEqual([]);
});

test('una sola conexión SSE, se corta y reanuda donde iba', async ({ page, casa }) => {
  const vistos: (string | undefined)[] = [];
  page.on('request', (r) => { if (r.url().endsWith('/api/v1/eventos')) vistos.push(r.headers()['last-event-id']); });
  await entrar(page, casa);
  await ir(page, casa, '/');
  vistos.length = 0;
  await ir(page, casa, '/');
  await page.waitForTimeout(700);
  const { n } = await casa.sim({ evento: 'latido', datos: { cuando: new Date().toISOString() } });
  for (const s of ['Red', 'Equipos', 'Casa']) { await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: s }).click(); await page.waitForTimeout(250); }
  expect(vistos).toEqual([undefined]);
  expect((await casa.sim({})).oyentes).toBe(1);
  await casa.sim({ cortar: true });
  await expect(page.getByText('Sin datos en vivo')).toBeVisible();
  // Mientras está cortado, cambia un estado: al reanudar debe llegar.
  await casa.sim({ evento: 'estado', datos: { equipo: uid(12), estado: 'caido', desde: new Date().toISOString() } });
  await expect.poll(() => vistos.length).toBe(2);
  expect(Number(vistos[1])).toBeGreaterThanOrEqual(n);
  await expect(page.getByRole('button', { name: 'Televisión, caído' })).toBeVisible();
  await expect(page.getByText('Sin datos en vivo')).toHaveCount(0);
});

test('contadores en vivo: cambian sin recargar y el lector de pantalla oye la cifra', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await casa.sim({ evento: 'internet', datos: { enLinea: true, modem: true, latenciaMs: 27, perdidaPct: 0, bajadaMbps: 1, subidaMbps: 1, velocidadMedida: null, consumoBajadaBps: 151e6, consumoSubidaBps: 2e6, caidas7d: 0, caidas30d: 0, ultimaCaida: null } });
  await expect(page.locator('.dicho .solo-lector').filter({ hasText: '151 Mb/s' })).toHaveCount(1);
  await expect(page.locator('.dicho .solo-lector').filter({ hasText: '27 ms' })).toHaveCount(1);
});

test('editor: mover, deshacer, rehacer, acomodar, guardar', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red');
  const nodo = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`);
  await nodo.waitFor();
  await page.waitForTimeout(600);
  const a = (await nodo.boundingBox())!;
  await page.mouse.move(a.x + 60, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(a.x + 20, a.y - 10, { steps: 4 });
  await page.mouse.move(a.x - 60, a.y + 180, { steps: 8 });
  await page.mouse.up();
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  const b = (await nodo.boundingBox())!;
  expect(Math.abs(b.y - a.y)).toBeGreaterThan(80);
  await page.keyboard.press('Control+z');
  await expect(page.getByRole('button', { name: 'Guardado' })).toBeDisabled();
  await expect.poll(async () => Math.round((await nodo.boundingBox())!.y)).toBe(Math.round(a.y));
  await page.keyboard.press('Control+Shift+z');
  await expect.poll(async () => Math.round((await nodo.boundingBox())!.y)).toBe(Math.round(b.y));
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.waitForTimeout(1500);
  await page.keyboard.press('Control+s');
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await page.reload();
  await nodo.waitFor();
  await expect(page.getByRole('button', { name: 'Guardado' })).toBeDisabled();
});

test('editor: conectar, agrupar, icono y avisar al salir', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const antes = await page.locator('.svelte-flow__edge').count();
  const nodo = (n: number) => page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`);
  await nodo(12).hover();
  const s = (await nodo(12).locator('.svelte-flow__handle-bottom').boundingBox())!, t = (await nodo(13).locator('.svelte-flow__handle-top').boundingBox())!;
  await page.mouse.move(s.x + 4, s.y + 4);
  await page.mouse.down();
  await page.mouse.move(t.x + 2, t.y + 2, { steps: 6 });
  await page.mouse.move(t.x + 4, t.y + 4, { steps: 3 });
  await page.mouse.up();
  await expect(page.locator('.svelte-flow__edge')).toHaveCount(antes + 1);
  await nodo(9).click();
  await page.keyboard.down('Control');
  await nodo(10).click();
  await page.keyboard.up('Control');
  await page.getByRole('button', { name: 'Agrupar' }).click();
  await expect(page.locator('.svelte-flow__node-grupo:not([data-id="00000000-0000-4000-8000-00000000c0e5"])')).toHaveCount(2); // sin contar «Dispositivos comunes» (1.20)
  await page.getByLabel('Título').fill('Estudio');
  await page.keyboard.press('Tab');
  await expect(page.locator('.svelte-flow__node-grupo').filter({ hasText: 'Estudio' })).toHaveCount(1);
  await nodo(17).click();
  await page.locator('.iconos').getByRole('button', { name: 'Servidor' }).click();
  await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click();
  await expect(page.getByRole('dialog')).toContainText('borrador sin guardar');
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  await page.reload();
  await expect(page.locator('.svelte-flow__edge')).toHaveCount(antes + 1);
});

test('editor: si alguien guardó antes, enseña la diferencia y deja poner lo mío encima', async ({ page, casa, request }) => {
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
  // Otro admin guarda desde su aparato.
  await request.post(`${casa.base}/api/v1/sesion`, { data: { usuario: 'admin', contrasena: 'x' } });
  await page.evaluate(async (id) => {
    const d = await (await fetch('/api/v1/red/diagramas/principal')).json();
    await fetch('/api/v1/red/diagramas/principal', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: d.revision, grupos: d.grupos, nodos: d.nodos.map((n: any) => (n.equipo === id ? { ...n, x: 77, y: 88 } : n)) }) });
  }, uid(13));
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  const d = page.getByRole('dialog', { name: 'Alguien guardó antes que tú' });
  await expect(d).toBeVisible();
  await expect(d.getByRole('row').filter({ hasText: 'Televisión' })).toContainText('lo tuyo');
  await expect(d.getByRole('row').filter({ hasText: 'Consola' })).toContainText('x 77, y 88');
  await d.getByRole('button', { name: /Poner lo mío encima/ }).click();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  const final = await page.evaluate(async () => (await fetch('/api/v1/red/diagramas/principal')).json());
  expect(final.nodos.find((n: any) => n.equipo === uid(13))).toMatchObject({ x: 77, y: 88 });
});

test('switch: aviso, PIN malo, PIN bueno y lectura de vuelta', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('9999');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('9999');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('alert')).toContainText('no es');
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.locator('.curso .caja.hecha')).toContainText(/Reiniciar PoE en Gi0\/10.*reiniciado/, { timeout: 10_000 });
});

test('switch: lo protegido no se ofrece', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/3:/ }).click();
  await expect(page.getByText('Puerto protegido')).toBeVisible();
  for (const n of ['Apagar', 'Reiniciar enlace', 'VLAN']) await expect(page.getByRole('button', { name: n, exact: true })).toHaveCount(0);
});

test('alta guiada, edición con choque, retiro y reactivación', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await page.getByRole('link', { name: 'Dar de alta' }).last().click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Nombre').fill('Cámara nueva');
  await page.getByLabel('Tipo').selectOption('camara');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.locator('.plano svg[role=img]').click({ position: { x: 300, y: 80 } });
  await expect(page.getByLabel('A lo largo (cm)')).not.toHaveValue('');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.getByText('00:00:5e:00:53:5b')).toBeVisible();
  await page.locator('.pie').getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Cámara nueva' })).toBeVisible();
  // Otro lo cambia mientras lo edito
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByLabel('Nombre', { exact: true }).fill('Cámara del patio');
  await page.evaluate(async () => { const id = location.pathname.split('/').pop(); const e = await (await fetch(`/api/v1/equipos/${id}`)).json(); await fetch(`/api/v1/equipos/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, notas: 'de otro' } }) }); });
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('dialog')).toContainText('de otro');
  await page.getByRole('button', { name: 'Seguir con lo mío' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Cámara del patio' })).toBeVisible();
  await page.getByRole('button', { name: 'Retirar' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Retirar' }).click();
  await page.getByRole('button', { name: 'Reactivar' }).click();
  await expect(page.getByRole('button', { name: 'Retirar' })).toBeVisible();
});

test('reemplazo: enseña el plan antes de hacerlo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`);
  await page.getByRole('button', { name: 'Reemplazar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('MAC del equipo nuevo').fill('00:00:5e:00:53:5b');
  await d.getByRole('button', { name: 'Ver qué pasaría' }).click();
  await expect(d.getByText('Falta a mano')).toBeVisible();
  await d.getByRole('button', { name: 'Reemplazar', exact: true }).click();
  await expect(page).not.toHaveURL(new RegExp(uid(14)));
  await expect(page.getByText('00:00:5e:00:53:5b')).toBeVisible();
});

test('comparación: saltos, solo diferencias y buscador', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  await page.getByRole('button', { name: 'Qué cambió' }).first().click();
  await expect(page.getByText('1 agregada')).toBeVisible();
  const filas = page.locator('.comp .r');
  const todas = await filas.count();
  expect(todas).toBeGreaterThan(100);
  await page.keyboard.press('n');
  await expect(page.locator('.r.actual')).not.toHaveCount(0);
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  expect(await filas.count()).toBeLessThan(40);
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  await page.getByPlaceholder('Buscar línea').fill('ntp server');
  await expect(page.locator('.r.aqui .h').first()).toBeInViewport();
});

test('máquina del tiempo: la barra mueve frente, plano y cifras', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tiempo');
  await page.locator('.chasis').waitFor();
  const antes = await page.locator('.chasis').innerHTML();
  await page.getByRole('slider', { name: 'Momento' }).press('PageDown');
  await page.getByRole('button', { name: '−1 h' }).click();
  await expect.poll(() => page.locator('.chasis').innerHTML()).not.toBe(antes);
});

test('paleta: con teclado, por nombre, por MAC y por vista', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/');
  await page.keyboard.press('/');
  await page.getByRole('combobox', { name: 'Buscar' }).fill('television');
  await expect(page.getByRole('option').first()).toContainText('Televisión');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(uid(12)));
  await page.keyboard.press('Control+k');
  await page.getByRole('combobox', { name: 'Buscar' }).fill('00:53:07');
  await expect(page.getByRole('option').first()).toContainText('Servidor');
  await page.getByRole('combobox', { name: 'Buscar' }).fill('bitac');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/bitacora/);
});

test('pared: llave por fragmento, no queda en la dirección, sin botones', async ({ page, casa }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const pedidas: string[] = [];
  page.on('request', (r) => pedidas.push(r.url()));
  await page.goto(`${casa.base}/pared#llave=mala-1`);
  await expect(page.getByRole('alert')).toBeVisible();
  await page.goto('about:blank');
  await page.goto(`${casa.base}/pared#llave=secreta-123`);
  await expect(page.getByText('En casa')).toBeVisible();
  expect(page.url()).toBe(`${casa.base}/pared`);
  expect(pedidas.some((u) => new URL(u).pathname.includes('secreta') || new URL(u).search.includes('secreta'))).toBe(false);
  await expect(page.locator('button:visible:not([tabindex="-1"])')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(true);
});

test('usuarios y pared: crear pide PIN', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/pared');
  await page.getByPlaceholder(/Nombre de la pantalla/).fill('Cocina');
  await page.getByRole('button', { name: 'Crear llave' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Crear llave' }).click();
  await expect(page.getByRole('dialog', { name: 'Llave creada' })).toContainText('/pared#llave=');
});

test('sin servidor: dice qué pasa y reintenta; un error de vista no tira lo demás', async ({ page, casa }) => {
  await page.route('**/api/v1/operacion/salud', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"codigo":"interno","mensaje":"Se rompió leyendo salud","idPeticion":"abcdef1234"}' }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await expect(page.getByText('Se rompió leyendo salud')).toBeVisible();
  await expect(page.getByText('El servidor', { exact: true })).toBeVisible();
  await page.unroute('**/api/v1/operacion/salud');
  await page.getByRole('button', { name: 'Reintentar' }).click();
  await expect(page.getByText('1 problema')).toBeVisible();
  await page.route('**/api/v1/sesion', (r) => r.abort());
  await page.reload();
  await expect(page.getByText('Tonatiuh no contesta')).toBeVisible();
});

test('tema Marfil: sin un solo dorado en los estilos', async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { tema: 'marfil' });
  await ir(page, casa, '/');
  const v = await page.evaluate(() => { const c = getComputedStyle(document.documentElement); return ['--luz', '--metal', '--hondo', '--brasa', '--filo', '--filo-fuerte'].map((k) => c.getPropertyValue(k).trim()); });
  for (const x of v) { const h = x.length === 4 ? x.replace(/[^#]/g, '$&$&') : x, [r, , b] = [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)); expect(r! - b!, x).toBeLessThan(20); }
});

test('sesión vencida: manda a entrar; un PIN malo no saca a nadie', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  await page.getByRole('button', { name: 'Descargar' }).first().click();
  await page.getByRole('dialog').getByLabel('PIN').fill('9999');
  await page.getByRole('dialog').getByRole('button', { name: 'Descargar' }).click();
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('no es');
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await page.evaluate(() => fetch('/api/v1/sesion', { method: 'DELETE' }));
  await page.getByRole('link', { name: 'Bitácora' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
});

test('salud en vivo: un equipo que cae vuelve a pedir los hallazgos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(1200); // que ya haya pedido lo suyo y el SSE esté abierto
  const pedida = page.waitForRequest((r) => r.url().endsWith('/operacion/salud'));
  await casa.sim({ evento: 'estado', datos: { equipo: uid(12), estado: 'caido', desde: new Date().toISOString() } });
  await pedida;
});
