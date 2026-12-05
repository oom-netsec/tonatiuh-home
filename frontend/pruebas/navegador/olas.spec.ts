// Olas 3 (paneles y escenas), 4a (programados) y 5 (reporte y tendencias), contrato 1.8.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

const P = (n: number) => uid(930 + n);
const panel = (n: number, x: object = {}) => ({ id: P(n), revision: 3, nombre: `Panel ${n}`, piezas: [{ id: 'a', tipo: 'internet', ancho: 1, alto: 1, titulo: null }, { id: 'b', tipo: 'presencia', ancho: 1, alto: 1, titulo: 'Quién está' }, { id: 'c', tipo: 'atender', ancho: 2, alto: 1, titulo: null }], escena: null, ...x });
const pon = (casa: { sim: (c: object) => Promise<unknown> }, u: string, l: object[], abre: string | null = null) => casa.sim({ paneles: { [u]: { paneles: l, abre } } });
const CAM = (n: number) => `cam-${n}`;
const pieza = (p: Page, n: string) => p.getByRole('region', { name: n, exact: true });

test('paneles: sin ninguno la portada queda como siempre; se crea, se agrega, se acomoda, se deshace y se guarda una vez', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const guardados: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT' && /\/paneles\/[0-9a-f-]+$/.test(r.url())) guardados.push(r.postDataJSON()); });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await expect(page.locator('.tira-paneles')).toHaveCount(0);
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('link', { name: 'Mis paneles' }).click();
  await expect(page.getByText('Todavía no tienes paneles.')).toBeVisible();
  await page.getByRole('button', { name: 'Panel nuevo' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre').fill('Noche');
  await d.getByRole('button', { name: 'Crear' }).click();
  await page.getByRole('button', { name: 'Agregar' }).click();
  await d.getByRole('button', { name: 'Internet' }).click();
  await expect(pieza(page, 'Internet')).toContainText('Hay internet');
  await page.getByRole('button', { name: 'Agregar' }).click();
  await d.getByRole('button', { name: 'Una gráfica' }).click(); // le falta elegir: se abre sola
  await d.getByLabel('Medición').selectOption({ index: 1 });
  await d.getByLabel('Título').fill('Procesador');
  await d.getByRole('button', { name: 'Listo' }).click();
  await expect(pieza(page, 'Procesador').locator('svg').first()).toBeVisible();
  await page.getByRole('button', { name: 'Mover Procesador' }).focus();
  await page.keyboard.press('Home');
  await page.keyboard.press('Shift+ArrowRight');
  await page.getByRole('button', { name: 'Deshacer' }).click(); // el tamaño
  await page.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  expect(guardados.length).toBe(1);
  expect(guardados[0].piezas.map((x: any) => [x.tipo, x.ancho])).toEqual([['grafica', 2], ['internet', 1]]);
  expect(guardados[0].revision).toBe(1);
  await page.reload();
  await expect(pieza(page, 'Procesador')).toBeVisible();
  await expect(page.locator('.tira-paneles')).toContainText('Noche');
});

test('el que abre al entrar, una sola vez; orden y cuál abre se guardan juntos; otra cuenta no ve los míos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1), panel(2)]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await page.getByRole('button', { name: 'Más' }).click();
  await page.getByRole('menuitem', { name: /^Ordenar/ }).click();
  const d = page.getByRole('dialog');
  await d.getByRole('button', { name: 'Mover Panel 2 antes' }).click();
  await d.getByLabel('Panel 2', { exact: true }).check();
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.locator('.tira-paneles a')).toHaveText(['Casa', /Panel 2/, /Panel 1/]);
  await page.goto(casa.base);
  await expect(page).toHaveURL(new RegExp(`id=${P(2)}`));
  await page.locator('.tira-paneles a').first().click();
  await expect(page.locator('.portada')).toBeVisible();
  await page.waitForTimeout(500);
  await expect(page).toHaveURL(/\/$/); // no regresa
  await entrar(page, casa, 'lector');
  await ir(page, casa, `/paneles?id=${P(2)}`);
  await expect(page.getByText('Todavía no tienes paneles.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Panel nuevo' })).toBeVisible(); // el lector hace los suyos
});

test('si otra pantalla lo guardó antes: dice qué cambió y se elige; salir sin guardar pregunta', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1)]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.getByRole('button', { name: 'Quitar Por atender' }).click();
  await page.evaluate(async ([id, l]) => fetch(`/api/v1/paneles/${id}`, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: 3, nombre: 'Otro nombre', piezas: l, escena: null }) }), [P(1), [{ id: 'a', tipo: 'internet', ancho: 2, alto: 1, titulo: null }, { id: 'z', tipo: 'impresion', ancho: 1, alto: 1, titulo: null }]] as const);
  await expect(page.getByRole('status').filter({ hasText: 'Otra pantalla guardó este panel' })).toBeVisible();
  await page.getByRole('button', { name: 'Guardar' }).click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Le puso «Otro nombre».');
  await expect(d).toContainText('Agregó: Impresión 3D.');
  await expect(d).toContainText('Quitó: Quién está, Por atender.');
  await expect(d).toContainText('Cambió: Internet.');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await page.locator('nav.secciones, [aria-label=Secciones]').getByRole('link', { name: 'Equipos' }).click();
  await expect(d).toContainText('Hay cambios sin guardar');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page).toHaveURL(/paneles/);
  await page.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Guardar lo mío encima' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  await expect(pieza(page, 'Quién está')).toBeVisible();
  await expect(pieza(page, 'Por atender')).toHaveCount(0);
});

test('lo que una pieza nombra y ya no existe se dice; una que no se conoce no rompe', async ({ page, casa, quejas }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1, { piezas: [{ id: 'a', tipo: 'camaras', ancho: 1, alto: 1, titulo: 'Cam', camaras: ['no-hay'] }, { id: 'b', tipo: 'estados', ancho: 1, alto: 1, titulo: 'Eq', equipos: [uid(999)] }, { id: 'c', tipo: 'puerto', ancho: 1, alto: 1, titulo: 'Pto', puerto: 'Gi9/9' }, { id: 'd', tipo: 'plano', ancho: 1, alto: 1, titulo: 'Pl', piso: 'sotano' }, { id: 'e', tipo: 'holograma', ancho: 1, alto: 1, titulo: 'Raro' }, { id: 'f', tipo: 'cifra', ancho: 1, alto: 1, titulo: 'Cif', metrica: 'sw.cpu' }, { id: 'g', tipo: 'plano', ancho: 2, alto: 2, titulo: 'Toda' }] })]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  for (const [n, t] of [['Cam', 'ya no existe'], ['Eq', 'ya no existe'], ['Pto', 'Gi9/9 ya no existe'], ['Pl', 'ya no existe'], ['Raro', 'no se conoce']] as const) await expect(pieza(page, n)).toContainText(t);
  await expect(pieza(page, 'Cif').locator('.numero, .n').first()).toBeVisible();
  await expect(pieza(page, 'Toda').locator('svg').first()).toBeVisible();
  expect(quejas).toEqual([]);
});

test('video: en Base apagado hasta tocarlo; una escena enciende lo suyo, con tope de 4 y cambia el tema solo mientras está abierta', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/camaras', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: Array.from({ length: 6 }, (_, i) => ({ ...l[0], id: CAM(i), nombre: `Cam ${i}` })) }); });
  const permisos: string[] = [];
  page.on('request', (r) => { const m = /camaras\/(cam-\d)\//.exec(r.url()); if (m && !permisos.includes(m[1]!)) permisos.push(m[1]!); });
  const cams = { id: 'a', tipo: 'camaras', ancho: 4, alto: 3, titulo: 'Todas', camaras: [0, 1, 2, 3, 4, 5].map(CAM) };
  await pon(casa, 'admin', [panel(1, { piezas: [cams] }), panel(2, { piezas: [cams], escena: { tema: 'marfil', camaras: [0, 1, 2, 3, 4].map(CAM), icono: 'luna' } })]);
  await page.setViewportSize({ width: 1180, height: 900 });
  await entrar(page, casa, 'admin', { nivel: 'base' });
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await page.waitForTimeout(900);
  expect(permisos).toEqual([]);
  await page.getByRole('button', { name: 'Encender Cam 2' }).click();
  await expect.poll(() => permisos).toEqual(['cam-2']);
  await expect(page.locator('html')).toHaveAttribute('data-tema', 'oro');
  await page.locator('.tira-paneles a', { hasText: 'Panel 2' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-tema', 'marfil');
  await expect.poll(() => permisos.length).toBeGreaterThanOrEqual(4);
  await page.waitForTimeout(600);
  expect(new Set(permisos).has('cam-5')).toBe(false);
  await expect(page.getByText('Espera su turno: 4 videos a la vez')).toHaveCount(1);
  await page.locator('.tira-paneles a').first().click();
  await expect(page.locator('html')).toHaveAttribute('data-tema', 'oro');
  expect(await page.evaluate(() => localStorage.getItem('tonatiuh.tema'))).toBe('oro');
  expect((await page.evaluate(async () => (await (await fetch('/api/v1/sesion')).json()).preferencias.tema))).toBe('oro');
});

test('video: el tope cuenta cada video, no cada cámara; quitar uno no apaga los otros; una pieza con la misma cámara repetida no truena', async ({ page, casa, quejas }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/camaras', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: [{ ...l[0], id: CAM(0), nombre: 'Cam 0' }] }); });
  let flujos = 0;
  await page.route('**/api/v1/camaras/*/flujo*', () => { flujos++; }); // no contesta: un intento por video
  const misma = Array.from({ length: 12 }, (_, i) => ({ id: `p${i}`, tipo: 'camaras', ancho: 1, alto: 1, titulo: `C${i}`, camaras: [CAM(0)] }));
  await pon(casa, 'admin', [panel(1, { piezas: misma }), panel(2, { piezas: [{ id: 'a', tipo: 'camaras', ancho: 2, alto: 2, titulo: 'Rep', camaras: [CAM(0), CAM(0), 'no-hay', 'no-hay'] }, { id: 'b', tipo: 'estados', ancho: 1, alto: 1, titulo: 'Eq', equipos: [uid(999), uid(999)] }, { id: 'c', tipo: 'presencia', ancho: 1, alto: 1, titulo: 'Pr', personas: [uid(999), uid(999)] }] })]);
  await page.setViewportSize({ width: 1366, height: 2400 });
  await entrar(page, casa, 'admin', { nivel: 'plus' });
  await ir(page, casa, `/paneles?id=${P(1)}`);
  const esperan = page.getByText('Espera su turno: 4 videos a la vez');
  await expect(esperan).toHaveCount(8);
  await page.waitForTimeout(400);
  expect(flujos).toBe(4);
  // El letrero no tapa el botón. Quitar uno que espera no mueve a nadie; quitar uno encendido deja entrar a otro, y los otros tres siguen.
  const apaga = (dice: string) => page.locator('.camara').filter({ hasText: dice }).first().getByRole('button', { name: 'Apagar Cam 0' }).click({ timeout: 5000 });
  await apaga('Espera su turno');
  await expect(esperan).toHaveCount(7);
  await page.waitForTimeout(300);
  expect(flujos).toBe(4);
  await apaga('Pidiendo');
  await expect(esperan).toHaveCount(6);
  await expect.poll(() => flujos).toBe(5);
  await page.locator('.tira-paneles a', { hasText: 'Panel 2' }).click();
  await expect(pieza(page, 'Rep').locator('.camara')).toHaveCount(1);
  await expect(pieza(page, 'Rep').getByText('ya no existe')).toHaveCount(1);
  await expect(pieza(page, 'Eq').locator('li')).toHaveCount(1);
  expect(quejas).toEqual([]);
});

test('en vivo: un aviso de paneles solo vuelve a pedir los paneles', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1)]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await expect(pieza(page, 'Quién está')).toBeVisible();
  await page.waitForTimeout(600);
  const pedidas: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/api/v1/')) pedidas.push(new URL(r.url()).pathname); });
  await pon(casa, 'admin', [panel(1, { nombre: 'Otro', revision: 4 })]);
  await casa.sim({ evento: 'inventario', datos: { objeto: 'panel', id: P(1) } });
  await expect(page.locator('.tira-paneles')).toContainText('Otro');
  await page.waitForTimeout(400);
  expect([...new Set(pedidas)]).toEqual(['/api/v1/paneles']);
});

test('pared: el panel que le pusieron, sin botones; si se quita, su pantalla de siempre', async ({ page, casa, context }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1)]);
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/pared');
  await page.getByLabel(/^Panel de/).first().selectOption({ label: 'Panel 1' });
  await expect(page.getByText('Listo.')).toBeVisible();
  const otro = await (await context.browser()!.newContext()).newPage();
  await otro.goto(`${casa.base}/pared#llave=una-llave-de-ensayo`);
  await expect(pieza(otro, 'Quién está')).toBeVisible();
  await expect(otro.locator('button, a')).toHaveCount(0);
  await page.getByLabel(/^Panel de/).first().selectOption({ label: 'La pantalla de siempre' });
  await expect(otro.locator('.hora')).toBeVisible();
  await otro.context().close();
});

test('programar: solo lo que se puede, dice cuándo le toca, avisa, pide PIN y «Entiendo»; se cancela sin PIN', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await expect(f.getByLabel('Puerto')).toHaveValue('Gi0/10');
  await f.getByLabel('Qué hace').selectOption('poe_reiniciar');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status')).toContainText(/Le toca:.*sábado.*04:30/);
  await f.getByRole('button', { name: 'Programar' }).click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Cada sábado, 04:30');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Programar' }).click();
  if (await d.getByText('Entiendo lo que se cae').count()) { await d.getByLabel('Entiendo lo que se cae').check(); await d.getByLabel('PIN').fill('1234'); await d.getByRole('button', { name: 'Programar' }).click(); }
  await expect(d).toHaveCount(0);
  const li = page.locator('li', { hasText: 'Reiniciar PoE en Gi0/10' });
  await expect(li).toContainText('la programó admin');
  await li.getByRole('button', { name: /^Cancelar/ }).click();
  await expect(d).toContainText('Lo que ya se hizo se queda');
  await expect(d.getByLabel('PIN')).toHaveCount(0);
  await d.getByRole('button', { name: 'Cancelar' }).last().click();
  await expect(li).toContainText('cancelada por admin');
  // Protegido: ni se ofrece, y lo dice.
  await page.getByRole('button', { name: 'Programar' }).first().click();
  await f.getByLabel('Puerto').selectOption('Gi0/3');
  await expect(f.getByRole('status')).toContainText('está protegido');
  await expect(f.getByLabel('Qué hace')).toBeDisabled();
});

test('programados: lo que no se hizo se dice con su motivo, y su historia por partes; un lector no manda nada', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/red/programados');
  const li = page.locator('li', { hasText: 'Cortar PoE en Gi0/9' });
  await expect(li).toContainText('No se hizo: A esa hora Tonatiuh no estaba corriendo');
  await expect(li.locator('.t-ok')).toHaveCount(0);
  await expect(page.locator('li', { hasText: 'Reiniciar enlace en Gi0/6' })).toContainText('Hoy no se podría: Gi0/6 tiene un plan sin cerrar');
  await li.getByText('Cómo ha salido').click();
  await expect(li.locator('time')).toHaveCount(30);
  await li.getByRole('button', { name: 'Cargar más' }).click();
  await expect(li.locator('time')).toHaveCount(41);
  await expect(page.getByRole('button', { name: /Programar|^Cancelar/ })).toHaveCount(0);
});

test('reporte: cifras, lo que no se midió se dice, causas desconocidas no rompen, se elige mes y se imprime sin navegación', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/reporte?mes=2026-11');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('noviembre de 2026');
  await expect(page.getByText('Se midió el 93 %. Hubo ratos sin medir')).toBeVisible();
  await expect(page.locator('.barras').first().locator('.hueco')).toHaveCount(2);
  await expect(page.getByText('De eso solo se guardan 30 días')).toBeVisible();
  await expect(page.getByText('algo_nuevo: 1')).toBeVisible();
  await page.getByLabel('Mes').selectOption('2026-12');
  await expect(page).toHaveURL(/mes=2026-12/);
  await expect(page.getByText(/Mes incompleto: con datos hasta/)).toBeVisible();
  await page.setViewportSize({ width: 688, height: 980 });
  await page.emulateMedia({ media: 'print' });
  await expect(page.locator('header.barra')).toBeHidden();
  await expect(page.getByRole('button', { name: 'Imprimir' })).toBeHidden();
  expect(await page.locator('.barras i').first().evaluate((e) => getComputedStyle(e).printColorAdjust)).toBe('exact');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  await page.emulateMedia({ media: 'screen' });
  // Sin nada medido no hay ceros ni rayas: lo dice.
  await page.route('**/api/v1/operacion/reportes/2026-11', async (r) => { const x = await (await r.fetch()).json(); Object.assign(x.internet, { disponibilidad: null, minutos: null, sinInternet: null, porProveedor: null, enCasa: null, latenciaMs: null, bajadaMbps: null, subidaMbps: null }); x.energia.kwh = null; Object.assign(x.caidas, { total: null, lista: [] }); x.cambios.configuracion = null; x.salud.incidentes = null; x.respaldos = [{ equipo: 'a', nombre: 'Switch', total: null, ultimo: null }]; await r.fulfill({ json: x }); });
  await ir(page, casa, '/operacion/reporte?mes=2026-11');
  await expect(page.locator('dd', { hasText: /^no se midió$/ })).toHaveCount(9);
  for (const x of ['Caídas: no se midió', 'Los incidentes no se alcanzaron a leer.', 'Switch: los de ese mes ya no se guardan']) await expect(page.getByText(x)).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/ninguna caída|null|NaN/i);
  await ir(page, casa, '/operacion/reporte?mes=2020-01');
  await expect(page.getByText('De ese mes no hay datos')).toBeVisible();
});

test('tendencias: antes y ahora con cuántas mediciones, regla, qué más lo explicaría y lo que no tiene historia; nunca dice que va a fallar', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tendencias');
  const li = page.locator('li', { hasText: 'Consola, Gi0/7' });
  await expect(li).toContainText('30,000 mediciones en 21 días');
  await expect(li).toContainText('Regla: Los últimos 7 días contra los 21 de antes');
  await expect(li).toContainText('También lo explicaría: Cambió el equipo conectado');
  await li.getByText('Ver la gráfica').click();
  await expect(li.locator('figure, .plano').first()).toBeVisible();
  await expect(page.locator('li', { hasText: 'Televisión, Gi0/6' })).toContainText('Confianza media');
  await expect(page.getByText('Hay 1 prueba de cable; hacen falta dos')).toBeVisible();
  expect(await page.locator('main').innerText()).not.toMatch(/va a fallar|fallará/i);
});

for (const idioma of ['es', 'en']) test(`${idioma}: paneles, programados, reporte y tendencias caben en 360 px y pasan AA`, async ({ page, casa }) => {
  test.setTimeout(90_000);
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1), panel(2, { escena: { tema: null, camaras: [], icono: 'cine' } })]);
  await page.setViewportSize({ width: 360, height: 740 });
  await entrar(page, casa, 'admin', { idioma, reducirMovimiento: true });
  for (const ruta of [`/paneles?id=${P(1)}`, '/red/programados?puerto=Gi0/10', '/operacion/reporte?mes=2026-11', '/operacion/tendencias']) {
    await ir(page, casa, ruta);
    await page.waitForTimeout(900);
    if (ruta.startsWith('/paneles')) await page.getByRole('button', { name: idioma === 'es' ? 'Acomodar' : 'Arrange' }).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), ruta).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).exclude('[inert]').analyze()).violations.map((v) => `${ruta} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  }
});

test('internet sin medir (enLinea nulo): la pieza y la pared dicen «sin dato», no «Sin internet» ni «Caído»', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await pon(casa, 'admin', [panel(1)]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await expect(pieza(page, 'Internet')).toContainText('Hay internet');
  const nulo = { enLinea: null, modem: null, latenciaMs: null, perdidaPct: null, bajadaMbps: null, subidaMbps: null, velocidadMedida: null, consumoBajadaBps: null, consumoSubidaBps: null, caidas7d: 0, caidas30d: 0, ultimaCaida: null };
  await casa.sim({ evento: 'internet', datos: nulo });
  await expect(pieza(page, 'Internet')).toContainText('Sin dato');
  await expect(pieza(page, 'Internet')).not.toContainText('Sin internet');
  await expect(pieza(page, 'Internet').locator('.t-caido')).toHaveCount(0);
  await ir(page, casa, '/pared');
  await casa.sim({ evento: 'internet', datos: nulo });
  const dd = page.locator('dt', { hasText: 'Internet' }).locator('+ dd');
  await expect(dd).toContainText('Sin dato');
  await expect(dd).not.toHaveClass(/t-caido/);
  await expect(page.getByText('Sin internet', { exact: false })).toHaveCount(0);
});

test('reporte: el más alto es el de verdad; sin nada medido no inventa 1', async ({ page, casa }) => {
  await page.route('**/api/v1/operacion/reportes/2026-11', async (r) => { const x = await (await r.fetch()).json(); x.dias = x.dias.map((d: any) => ({ ...d, sinInternet: null, bajadaGb: 0.4 })); await r.fulfill({ json: x }); });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/reporte?mes=2026-11');
  const fig = (t: string) => page.locator('figure', { hasText: t });
  await expect(fig('Bajada por día').getByRole('img')).toHaveAttribute('aria-label', 'Bajada por día. El más alto: 0.4 GB');
  await expect(fig('Bajada por día')).toContainText('0.4 GB');
  await expect(fig('Bajada por día').locator('i').first()).toHaveAttribute('style', /height: 100%/);
  await expect(fig('Minutos sin internet por día').getByRole('img')).toHaveAttribute('aria-label', /no se midió/);
  await expect(fig('Minutos sin internet por día')).not.toContainText('1 min');
});

test('pieza Puerto: si la última lectura del switch falló, lo dice (auditoría)', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/red/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, error: 'No contestó por SNMP' } }); });
  await pon(casa, 'admin', [panel(1, { piezas: [{ id: 'a', tipo: 'puerto', ancho: 1, alto: 1, titulo: 'Pto', puerto: 'Gi0/6' }] })]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await expect(pieza(page, 'Pto')).toContainText('La última lectura del switch falló: No contestó por SNMP');
});

test('pieza Cifra: no vuelve a pedir su serie con cada evento de tráfico (auditoría)', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let n = 0;
  page.on('request', (r) => { if (r.url().includes('/operacion/metricas/')) n++; });
  await pon(casa, 'admin', [panel(1, { piezas: [{ id: 'f', tipo: 'cifra', ancho: 1, alto: 1, titulo: 'Cif', metrica: 'sw.cpu' }] })]);
  await entrar(page, casa);
  await ir(page, casa, `/paneles?id=${P(1)}`);
  await expect(pieza(page, 'Cif').locator('.numero, .n').first()).toBeVisible();
  await page.waitForTimeout(500);
  const antes = n;
  for (let i = 0; i < 3; i++) await casa.sim({ evento: 'trafico', datos: { cuando: new Date().toISOString(), puertos: [] } });
  await page.waitForTimeout(1000);
  expect(n).toBe(antes);
});
