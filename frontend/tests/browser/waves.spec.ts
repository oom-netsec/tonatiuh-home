// Waves 3 (panels and scenes), 4a (scheduled) and 5 (report and trends), contract 1.8.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

const P = (n: number) => uid(930 + n);
const panel = (n: number, x: object = {}) => ({ id: P(n), revision: 3, name: `Panel ${n}`, pieces: [{ id: 'a', type: 'internet', width: 1, height: 1, title: null }, { id: 'b', type: 'presence', width: 1, height: 1, title: 'Quién está' }, { id: 'c', type: 'serve', width: 2, height: 1, title: null }], scene: null, ...x });
const put = (home: { sim: (c: object) => Promise<unknown> }, u: string, l: object[], opens: string | null = null) => home.sim({ panels: { [u]: { panels: l, opens } } });
const CAM = (n: number) => `cam-${n}`;
const piece = (p: Page, n: string) => p.getByRole('region', { name: n, exact: true });

test('paneles: sin ninguno la portada queda como siempre; se crea, se agrega, se acomoda, se deshace y se guarda una vez', async ({ page, home }) => {
  await home.sim({ silence: true });
  const saved: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT' && /\/panels\/[0-9a-f-]+$/.test(r.url())) saved.push(r.postDataJSON()); });
  await login(page, home);
  await go(page, home, '/');
  await expect(page.locator('.panels-strip')).toHaveCount(0);
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('link', { name: 'Mis paneles' }).click();
  await expect(page.getByText('Todavía no tienes paneles.')).toBeVisible();
  await page.getByRole('button', { name: 'Panel nuevo' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre').fill('Noche');
  await d.getByRole('button', { name: 'Crear' }).click();
  await page.getByRole('button', { name: 'Agregar' }).click();
  await d.getByRole('button', { name: 'Internet' }).click();
  await expect(piece(page, 'Internet')).toContainText('Hay internet');
  await page.getByRole('button', { name: 'Agregar' }).click();
  await d.getByRole('button', { name: 'Una gráfica' }).click(); // it still needs a choice: it opens on its own
  await d.getByLabel('Medición').selectOption({ index: 1 });
  await d.getByLabel('Título').fill('Procesador');
  await d.getByRole('button', { name: 'Listo' }).click();
  await expect(piece(page, 'Procesador').locator('svg').first()).toBeVisible();
  await page.getByRole('button', { name: 'Mover Procesador' }).focus();
  await page.keyboard.press('Home');
  await page.keyboard.press('Shift+ArrowRight');
  await page.getByRole('button', { name: 'Deshacer' }).click(); // the size
  await page.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  expect(saved.length).toBe(1);
  expect(saved[0].pieces.map((x: any) => [x.type, x.width])).toEqual([['chart', 2], ['internet', 1]]);
  expect(saved[0].revision).toBe(1);
  await page.reload();
  await expect(piece(page, 'Procesador')).toBeVisible();
  await expect(page.locator('.panels-strip')).toContainText('Noche');
});

test('el que abre al entrar, una sola vez; orden y cuál abre se guardan juntos; otra cuenta no ve los míos', async ({ page, home }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1), panel(2)]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await page.getByRole('button', { name: 'Más' }).click();
  await page.getByRole('menuitem', { name: /^Ordenar/ }).click();
  const d = page.getByRole('dialog');
  await d.getByRole('button', { name: 'Mover Panel 2 antes' }).click();
  await d.getByLabel('Panel 2', { exact: true }).check();
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.locator('.panels-strip a')).toHaveText(['Casa', /Panel 2/, /Panel 1/]);
  await page.goto(home.base);
  await expect(page).toHaveURL(new RegExp(`id=${P(2)}`));
  await page.locator('.panels-strip a').first().click();
  await expect(page.locator('.cover')).toBeVisible();
  await page.waitForTimeout(500);
  await expect(page).toHaveURL(/\/$/); // does not go back
  await login(page, home, 'viewer');
  await go(page, home, `/panels?id=${P(2)}`);
  await expect(page.getByText('Todavía no tienes paneles.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Panel nuevo' })).toBeVisible(); // the viewer makes their own
});

test('si otra pantalla lo guardó antes: dice qué cambió y se elige; salir sin guardar pregunta', async ({ page, home }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1)]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.getByRole('button', { name: 'Quitar Por atender' }).click();
  await page.evaluate(async ([id, l]) => fetch(`/api/v1/panels/${id}`, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: 3, name: 'Otro nombre', pieces: l, scene: null }) }), [P(1), [{ id: 'a', type: 'internet', width: 2, height: 1, title: null }, { id: 'z', type: 'print', width: 1, height: 1, title: null }]] as const);
  await expect(page.getByRole('status').filter({ hasText: 'Otra pantalla guardó este panel' })).toBeVisible();
  await page.getByRole('button', { name: 'Guardar' }).click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('Le puso «Otro nombre».');
  await expect(d).toContainText('Agregó: Impresión 3D.');
  await expect(d).toContainText('Quitó: Quién está, Por atender.');
  await expect(d).toContainText('Cambió: Internet.');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await page.locator('nav.sections, [aria-label=Secciones]').getByRole('link', { name: 'Equipos' }).click();
  await expect(d).toContainText('Hay cambios sin guardar');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page).toHaveURL(/panels/);
  await page.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Guardar lo mío encima' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  await expect(piece(page, 'Quién está')).toBeVisible();
  await expect(piece(page, 'Por atender')).toHaveCount(0);
});

test('lo que una pieza nombra y ya no existe se dice; una que no se conoce no rompe', async ({ page, home, complaints }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1, { pieces: [{ id: 'a', type: 'cameras', width: 1, height: 1, title: 'Cam', cameras: ['not-there'] }, { id: 'b', type: 'states', width: 1, height: 1, title: 'Eq', devices: [uid(999)] }, { id: 'c', type: 'port', width: 1, height: 1, title: 'Pto', port: 'Gi9/9' }, { id: 'd', type: 'floorPlan', width: 1, height: 1, title: 'Pl', floor: 'sotano' }, { id: 'e', type: 'holograma', width: 1, height: 1, title: 'Raro' }, { id: 'f', type: 'number', width: 1, height: 1, title: 'Cif', metric: 'sw.cpu' }, { id: 'g', type: 'floorPlan', width: 2, height: 2, title: 'Toda' }] })]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  for (const [n, t] of [['Cam', 'ya no existe'], ['Eq', 'ya no existe'], ['Pto', 'Gi9/9 ya no existe'], ['Pl', 'ya no existe'], ['Raro', 'no se conoce']] as const) await expect(piece(page, n)).toContainText(t);
  await expect(piece(page, 'Cif').locator('.number, .n').first()).toBeVisible();
  await expect(piece(page, 'Toda').locator('svg').first()).toBeVisible();
  expect(complaints).toEqual([]);
});

test('video: en Base apagado hasta tocarlo; una escena enciende lo suyo, con tope de 4 y cambia el tema solo mientras está abierta', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/cameras', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: Array.from({ length: 6 }, (_, i) => ({ ...l[0], id: CAM(i), name: `Cam ${i}` })) }); });
  const permissions: string[] = [];
  page.on('request', (r) => { const m = /cameras\/(cam-\d)\//.exec(r.url()); if (m && !permissions.includes(m[1]!)) permissions.push(m[1]!); });
  const cams = { id: 'a', type: 'cameras', width: 4, height: 3, title: 'Todas', cameras: [0, 1, 2, 3, 4, 5].map(CAM) };
  await put(home, 'admin', [panel(1, { pieces: [cams] }), panel(2, { pieces: [cams], scene: { theme: 'ivory', cameras: [0, 1, 2, 3, 4].map(CAM), icon: 'moon' } })]);
  await page.setViewportSize({ width: 1180, height: 900 });
  await login(page, home, 'admin', { level: 'base' });
  await go(page, home, `/panels?id=${P(1)}`);
  await page.waitForTimeout(900);
  expect(permissions).toEqual([]);
  await page.getByRole('button', { name: 'Encender Cam 2' }).click();
  await expect.poll(() => permissions).toEqual(['cam-2']);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'gold');
  await page.locator('.panels-strip a', { hasText: 'Panel 2' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'ivory');
  await expect.poll(() => permissions.length).toBeGreaterThanOrEqual(4);
  await page.waitForTimeout(600);
  expect(new Set(permissions).has('cam-5')).toBe(false);
  await expect(page.getByText('Espera su turno: 4 videos a la vez')).toHaveCount(1);
  await page.locator('.panels-strip a').first().click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'gold');
  expect(await page.evaluate(() => localStorage.getItem('tonatiuh.theme'))).toBe('gold');
  expect((await page.evaluate(async () => (await (await fetch('/api/v1/session')).json()).preferences.theme))).toBe('gold');
});

test('video: el tope cuenta cada video, no cada cámara; quitar uno no apaga los otros; una pieza con la misma cámara repetida no truena', async ({ page, home, complaints }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/cameras', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: [{ ...l[0], id: CAM(0), name: 'Cam 0' }] }); });
  let streams = 0;
  await page.route('**/api/v1/cameras/*/stream*', () => { streams++; }); // no answer: one try per video
  const same = Array.from({ length: 12 }, (_, i) => ({ id: `p${i}`, type: 'cameras', width: 1, height: 1, title: `C${i}`, cameras: [CAM(0)] }));
  await put(home, 'admin', [panel(1, { pieces: same }), panel(2, { pieces: [{ id: 'a', type: 'cameras', width: 2, height: 2, title: 'Rep', cameras: [CAM(0), CAM(0), 'not-there', 'not-there'] }, { id: 'b', type: 'states', width: 1, height: 1, title: 'Eq', devices: [uid(999), uid(999)] }, { id: 'c', type: 'presence', width: 1, height: 1, title: 'Pr', people: [uid(999), uid(999)] }] })]);
  await page.setViewportSize({ width: 1366, height: 2400 });
  await login(page, home, 'admin', { level: 'plus' });
  await go(page, home, `/panels?id=${P(1)}`);
  const wait = page.getByText('Espera su turno: 4 videos a la vez');
  await expect(wait).toHaveCount(8);
  await page.waitForTimeout(400);
  expect(streams).toBe(4);
  // The sign does not cover the button. Removing a waiting one moves nobody; removing a playing one lets another in, and the other three keep going.
  const turnsoff = (says: string) => page.locator('.camera').filter({ hasText: says }).first().getByRole('button', { name: 'Apagar Cam 0' }).click({ timeout: 5000 });
  await turnsoff('Espera su turno');
  await expect(wait).toHaveCount(7);
  await page.waitForTimeout(300);
  expect(streams).toBe(4);
  await turnsoff('Pidiendo');
  await expect(wait).toHaveCount(6);
  await expect.poll(() => streams).toBe(5);
  await page.locator('.panels-strip a', { hasText: 'Panel 2' }).click();
  await expect(piece(page, 'Rep').locator('.camera')).toHaveCount(1);
  await expect(piece(page, 'Rep').getByText('ya no existe')).toHaveCount(1);
  await expect(piece(page, 'Eq').locator('li')).toHaveCount(1);
  expect(complaints).toEqual([]);
});

test('en vivo: un aviso de paneles solo vuelve a pedir los paneles', async ({ page, home }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1)]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await expect(piece(page, 'Quién está')).toBeVisible();
  await page.waitForTimeout(600);
  const requested: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/api/v1/')) requested.push(new URL(r.url()).pathname); });
  await put(home, 'admin', [panel(1, { name: 'Otro', revision: 4 })]);
  await home.sim({ event: 'inventory', data: { object: 'panel', id: P(1) } });
  await expect(page.locator('.panels-strip')).toContainText('Otro');
  await page.waitForTimeout(400);
  expect([...new Set(requested)]).toEqual(['/api/v1/panels']);
});

test('pared: el panel que le pusieron, sin botones; si se quita, su pantalla de siempre', async ({ page, home, context }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1)]);
  await login(page, home);
  await go(page, home, '/settings/wall');
  await page.getByLabel(/^Panel de/).first().selectOption({ label: 'Panel 1' });
  await expect(page.getByText('Listo.')).toBeVisible();
  const other = await (await context.browser()!.newContext()).newPage();
  await other.goto(`${home.base}/wall#key=una-llave-de-ensayo`);
  await expect(piece(other, 'Quién está')).toBeVisible();
  await expect(other.locator('button, a')).toHaveCount(0);
  await page.getByLabel(/^Panel de/).first().selectOption({ label: 'La pantalla de siempre' });
  await expect(other.locator('.hour')).toBeVisible();
  await other.context().close();
});

test('programar: solo lo que se puede, dice cuándo le toca, avisa, pide PIN y «Entiendo»; se cancela sin PIN', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/10');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Programar/ }).click();
  const f = page.getByRole('form', { name: 'Programar' });
  await expect(f.getByLabel('Puerto')).toHaveValue('Gi0/10');
  await f.getByLabel('Qué hace').selectOption('poe_restart');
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
  // Protected: not even offered, and it says so.
  await page.getByRole('button', { name: 'Programar' }).first().click();
  await f.getByLabel('Puerto').selectOption('Gi0/2');
  await expect(f.getByRole('status')).toContainText('está protegido');
  await expect(f.getByLabel('Qué hace')).toBeDisabled();
});

test('programados: lo que no se hizo se dice con su motivo, y su historia por partes; un lector no manda nada', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'viewer');
  await go(page, home, '/network/scheduled-changes');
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

test('reporte: cifras, lo que no se midió se dice, causas desconocidas no rompen, se elige mes y se imprime sin navegación', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/report?month=2026-11');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('noviembre de 2026');
  await expect(page.getByText('Se midió el 93 %. Hubo ratos sin medir')).toBeVisible();
  await expect(page.locator('.bars').first().locator('.gap')).toHaveCount(2);
  await expect(page.getByText('De eso solo se guardan 30 días')).toBeVisible();
  await expect(page.getByText('algo_nuevo: 1')).toBeVisible();
  await page.getByLabel('Mes').selectOption('2026-12');
  await expect(page).toHaveURL(/month=2026-12/);
  await expect(page.getByText(/Mes incompleto: con datos hasta/)).toBeVisible();
  await page.setViewportSize({ width: 688, height: 980 });
  await page.emulateMedia({ media: 'print' });
  await expect(page.locator('header.bar')).toBeHidden();
  await expect(page.getByRole('button', { name: 'Imprimir' })).toBeHidden();
  expect(await page.locator('.bars i').first().evaluate((e) => getComputedStyle(e).printColorAdjust)).toBe('exact');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  await page.emulateMedia({ media: 'screen' });
  // With nothing measured there are no zeros or dashes: it says so.
  await page.route('**/api/v1/operations/reports/2026-11', async (r) => { const x = await (await r.fetch()).json(); Object.assign(x.internet, { availability: null, minutes: null, noInternet: null, byProvider: null, atHome: null, latencyMs: null, downloadMbps: null, uploadMbps: null }); x.power.kwh = null; Object.assign(x.outages, { total: null, list: [] }); x.changes.configuration = null; x.health.incidents = null; x.backups = [{ device: 'a', name: 'Switch', total: null, last: null }]; await r.fulfill({ json: x }); });
  await go(page, home, '/operations/report?month=2026-11');
  await expect(page.locator('dd', { hasText: /^no se midió$/ })).toHaveCount(9);
  for (const x of ['Caídas: no se midió', 'Los incidentes no se alcanzaron a leer.', 'Switch: los de ese mes ya no se guardan']) await expect(page.getByText(x)).toBeVisible();
  await expect(page.locator('main')).not.toContainText(/ninguna caída|null|NaN/i);
  await go(page, home, '/operations/report?month=2020-01');
  await expect(page.getByText('De ese mes no hay datos')).toBeVisible();
});

test('tendencias: antes y ahora con cuántas mediciones, regla, qué más lo explicaría y lo que no tiene historia; nunca dice que va a fallar', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/trends');
  const li = page.locator('li', { hasText: 'Consola, Gi0/7' });
  await expect(li).toContainText('30,000 mediciones en 21 días');
  await expect(li).toContainText('Regla: Los últimos 7 días contra los 21 de antes');
  await expect(li).toContainText('También lo explicaría: Cambió el equipo conectado');
  await li.getByText('Ver la gráfica').click();
  await expect(li.locator('figure, .floorPlan').first()).toBeVisible();
  await expect(page.locator('li', { hasText: 'Televisión, Gi0/6' })).toContainText('Confianza media');
  await expect(page.getByText('Hay 1 prueba de cable; hacen falta dos')).toBeVisible();
  expect(await page.locator('main').innerText()).not.toMatch(/va a fallar|fallará/i);
});

for (const language of ['es', 'en']) test(`${language}: paneles, programados, reporte y tendencias caben en 360 px y pasan AA`, async ({ page, home }) => {
  test.setTimeout(90_000);
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1), panel(2, { scene: { theme: null, cameras: [], icon: 'cinema' } })]);
  await page.setViewportSize({ width: 360, height: 740 });
  await login(page, home, 'admin', { language, reduceMotion: true });
  for (const path of [`/panels?id=${P(1)}`, '/network/scheduled-changes?port=Gi0/10', '/operations/report?month=2026-11', '/operations/trends']) {
    await go(page, home, path);
    await page.waitForTimeout(900);
    if (path.startsWith('/panels')) await page.getByRole('button', { name: language === 'es' ? 'Acomodar' : 'Arrange' }).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).exclude('[inert]').analyze()).violations.map((v) => `${path} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  }
});

test('internet sin medir (enLinea nulo): la pieza y la pared dicen «sin dato», no «Sin internet» ni «Caído»', async ({ page, home }) => {
  await home.sim({ silence: true });
  await put(home, 'admin', [panel(1)]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await expect(piece(page, 'Internet')).toContainText('Hay internet');
  const none = { online: null, modem: null, latencyMs: null, lossPct: null, downloadMbps: null, uploadMbps: null, measuredSpeed: null, downloadUsageBps: null, uploadUsageBps: null, outages7d: 0, outages30d: 0, lastOutage: null };
  await home.sim({ event: 'internet', data: none });
  await expect(piece(page, 'Internet')).toContainText('Sin dato');
  await expect(piece(page, 'Internet')).not.toContainText('Sin internet');
  await expect(piece(page, 'Internet').locator('.down-t')).toHaveCount(0);
  await go(page, home, '/wall');
  await home.sim({ event: 'internet', data: none });
  const dd = page.locator('dt', { hasText: 'Internet' }).locator('+ dd');
  await expect(dd).toContainText('Sin dato');
  await expect(dd).not.toHaveClass(/down-t/);
  await expect(page.getByText('Sin internet', { exact: false })).toHaveCount(0);
});

test('reporte: el más alto es el de verdad; sin nada medido no inventa 1', async ({ page, home }) => {
  await page.route('**/api/v1/operations/reports/2026-11', async (r) => { const x = await (await r.fetch()).json(); x.days = x.days.map((d: any) => ({ ...d, noInternet: null, downloadGb: 0.4 })); await r.fulfill({ json: x }); });
  await login(page, home);
  await go(page, home, '/operations/report?month=2026-11');
  const fig = (t: string) => page.locator('figure', { hasText: t });
  await expect(fig('Bajada por día').getByRole('img')).toHaveAttribute('aria-label', 'Bajada por día. El más alto: 0.4 GB');
  await expect(fig('Bajada por día')).toContainText('0.4 GB');
  await expect(fig('Bajada por día').locator('i').first()).toHaveAttribute('style', /height: 100%/);
  await expect(fig('Minutos sin internet por día').getByRole('img')).toHaveAttribute('aria-label', /no se midió/);
  await expect(fig('Minutos sin internet por día')).not.toContainText('1 min');
});

test('pieza Puerto: si la última lectura del switch falló, lo dice (auditoría)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/network/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, error: 'No contestó por SNMP' } }); });
  await put(home, 'admin', [panel(1, { pieces: [{ id: 'a', type: 'port', width: 1, height: 1, title: 'Pto', port: 'Gi0/6' }] })]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await expect(piece(page, 'Pto')).toContainText('La última lectura del switch falló: No contestó por SNMP');
});

test('pieza Cifra: no vuelve a pedir su serie con cada evento de tráfico (auditoría)', async ({ page, home }) => {
  await home.sim({ silence: true });
  let n = 0;
  page.on('request', (r) => { if (r.url().includes('/operations/metrics/')) n++; });
  await put(home, 'admin', [panel(1, { pieces: [{ id: 'f', type: 'number', width: 1, height: 1, title: 'Cif', metric: 'sw.cpu' }] })]);
  await login(page, home);
  await go(page, home, `/panels?id=${P(1)}`);
  await expect(piece(page, 'Cif').locator('.number, .n').first()).toBeVisible();
  await page.waitForTimeout(500);
  const before = n;
  for (let i = 0; i < 3; i++) await home.sim({ event: 'traffic', data: { when: new Date().toISOString(), ports: [] } });
  await page.waitForTimeout(1000);
  expect(n).toBe(before);
});
