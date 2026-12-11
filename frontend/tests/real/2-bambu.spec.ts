// The 3D printer against the fake cloud: MQTT with TLS, tasks and images API. The services are the real ones.
import { expect, until, go, test } from './base';

const now = (home: any) => home.request('viewer', 'GET', '/devices/bambu');
const inScreen = (page: any) => page.locator('section.bambu');

test('todo lo que dice la impresora, en vivo y en español', async ({ page, home, spy }) => {
  await home.session(page.context(), 'viewer');
  await go(page, home, '/devices/connectors');
  const s = inScreen(page);
  await expect(s.getByRole('heading', { name: 'Pieza de ejemplo' })).toBeVisible();
  await expect(s).toContainText('capa 84 de 200');
  await expect(s).toContainText('Imprimiendo');
  await expect(s).toContainText('PETG');
  await expect(s).toContainText('bandeja 2, en uso');
  for (const [g, t] of [['PAUSE', 'En pausa'], ['FINISH', 'Terminada'], ['FAILED', 'Falló'], ['IDLE', 'En espera'], ['PREPARE', 'Preparando'], ['SLICING', 'Laminando'], ['INIT', 'Iniciando'], ['RARO', 'Desconocido'], ['RUNNING', 'Imprimiendo']]) {
    const n = spy.responses.length;
    await page.waitForTimeout(2100); // the collector delivers a state change at once, at most one every 2 s
    await home.sent('/bambu', { gcode_state: g });
    await expect(s, g).toContainText(t!, { timeout: 4000 }); // through the event: nobody reloaded
    expect(spy.responses.length).toBe(n);
  }
  await home.sent('/bambu', { print_error: 0x0300400c, hms: [{ attr: 0x07002000, code: 0x00020001 }] });
  await expect(s).toContainText('Error 0300-400C', { timeout: 20_000 });
  await expect(s).toContainText('Aviso HMS_0700_2000_0002_0001');
  await home.sent('/bambu', { print_error: 0, hms: [] });
  await expect(s).not.toContainText('Error 0300', { timeout: 20_000 });
  expect(spy.complaints).toEqual([]);
});

test('portada: se ve, y al cambiar de pieza cambia sin recargar', async ({ page, home, spy }) => {
  await home.session(page.context(), 'viewer');
  await go(page, home, '/devices/connectors');
  const side = () => page.locator('img.cover').evaluate((x: HTMLImageElement) => x.naturalWidth).catch(() => 0);
  await expect.poll(side).toBe(64);
  await home.sent('/bambu', { task_id: '222', subtask_name: 'Otra pieza', gcode_state: 'PREPARE' });
  await expect(page.getByRole('heading', { name: 'Otra pieza' })).toBeVisible({ timeout: 20_000 });
  await expect.poll(side, { timeout: 10_000 }).toBe(96);
  // a task with no image in the cloud: 404, and neither the previous image nor a broken one stays in its place
  await home.sent('/bambu', { task_id: '333', subtask_name: 'Sin imagen', gcode_state: 'RUNNING' });
  await expect(page.getByRole('heading', { name: 'Sin imagen' })).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('img.cover')).toHaveCount(0);
  // and the next one does have one: it shows again
  await home.sent('/bambu', { task_id: '111', subtask_name: 'Pieza de ejemplo', gcode_state: 'PAUSE' });
  await expect.poll(side, { timeout: 20_000 }).toBe(64);
  // local print: no cover
  await page.waitForTimeout(2100);
  await home.sent('/bambu', { task_id: '0', subtask_name: 'Local', gcode_state: 'RUNNING' });
  await expect(page.getByRole('heading', { name: 'Local' })).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('img.cover')).toHaveCount(0);
  await home.sent('/bambu', { task_id: '111', subtask_name: 'Pieza de ejemplo', gcode_state: 'PREPARE' });
  expect(spy.complaints).toEqual([]);
});

test('luz: solo admin; prende, y 409 y 503 con su mensaje', async ({ page, home, browser, spy }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/connectors');
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.locator('.progress .box.done', { hasText: 'encendida' })).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole('button', { name: 'Apagar la luz' })).toBeVisible();
  const c = await browser.newContext();
  await home.session(c, 'viewer');
  const p = await c.newPage();
  await go(p, home, '/devices/connectors');
  await expect(p.getByText('Luz encendida', { exact: true })).toBeVisible({ timeout: 7000 });
  await expect(p.getByRole('button', { name: /la luz/ })).toHaveCount(0);
  await home.sent('/light/deny');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(page.locator('.progress .box.failed', { hasText: 'la impresora no aceptó el cambio de luz' })).toBeVisible({ timeout: 15_000 });
  await home.sent('/light/mute');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(page.locator('.progress .box.failed', { hasText: 'El equipo no contesta' })).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole('button', { name: 'Apagar la luz' })).toBeVisible(); // stays as it was
  await home.sent('/light/on');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(p.getByText('Luz apagada', { exact: true })).toBeVisible({ timeout: 7000 }); // the viewer learns it through the event
  await c.close();
  expect(spy.responses.map((x) => x.state)).toEqual([409, 503]);
  expect(spy.complaints).toEqual([]);
});

test('apagada: lo dice, y la luz contesta 409 con su mensaje', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/connectors');
  await home.sent('/event/disconnected');
  await expect(inScreen(page)).toContainText('desconectada', { timeout: 30_000 });
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.getByText('La impresora 3D está desconectada')).toBeVisible();
  await home.sent('/bambu', { gcode_state: 'RUNNING' });
  await expect(inScreen(page)).not.toContainText('desconectada', { timeout: 30_000 });
});

test('luz sin configurar en el ejecutor: 503 con su mensaje', async ({ page, home }) => {
  home.configure({ collector: true, executor: false });
  await home.stop('executor');
  home.launch('executor');
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/connectors');
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.locator('.progress .box.failed', { hasText: 'La impresora 3D no está configurada en el ejecutor' })).toBeVisible({ timeout: 15_000 });
  home.configure();
  await home.stop('executor');
  home.launch('executor');
});

test('«Vuelve a vincular la impresora»: sale sola, con lo último que se leyó, y en Fuentes', async ({ page, home, browser }) => {
  const c = await browser.newContext();
  await home.session(c, 'viewer');
  const p = await c.newPage();
  await go(p, home, '/settings/sources');
  await home.session(page.context(), 'viewer');
  await go(page, home, '/devices/connectors');
  await home.sent('/identity/bad');
  await home.stop('collector');
  home.launch('collector');
  await until('que la API lo diga', async () => (await now(home)).errors.some((x: string) => x.startsWith('Link the printer again')), 60_000);
  await expect(inScreen(page)).toContainText('Vuelve a vincular la impresora', { timeout: 5000 }); // without reloading
  await expect(inScreen(page)).toContainText('Pieza de ejemplo');
  await expect(p.locator('tr', { hasText: 'Impresora 3D' })).toContainText('Vuelve a vincular la impresora');
  await c.close();
  // the freshly started core has nothing to show: 503 with the same notice
  await home.stop('core');
  home.launch('core');
  await until('el aviso otra vez', async () => { try { await now(home); return false; } catch (x) { return String(x).includes('503') && String(x).includes('Link the printer again'); } }, 90_000);
  await go(page, home, '/devices/connectors');
  await expect(page.getByRole('status').filter({ hasText: 'Vuelve a vincular la impresora' })).toBeVisible();
  // it links again: restarting the collector with another token is enough
  await home.sent('/identity/good');
  await home.stop('collector');
  home.launch('collector');
  await until('que vuelva', async () => (await now(home)).online, 60_000);
  await expect(inScreen(page)).toContainText('Pieza de ejemplo', { timeout: 10_000 }); // on its own, without reloading
});

test('la nube corta y al volver rechaza el token: también sale sola', async ({ page, home }) => {
  try {
    await until('la impresora', async () => (await now(home)).online);
    await home.session(page.context(), 'viewer');
    await go(page, home, '/devices/connectors');
    await home.sent('/identity/bad');
    await until('que la API lo diga', async () => (await now(home)).errors.some((x: string) => x.startsWith('Link the printer again')), 60_000);
    await expect(inScreen(page)).toContainText('Vuelve a vincular la impresora', { timeout: 5000 });
  } finally {
    await home.sent('/identity/good');
    await home.stop('collector');
    home.launch('collector');
  }
});

test('sin configurar: lo dice en calma y las demás lecturas siguen', async ({ page, home }) => {
  home.configure({ collector: false, executor: false });
  await home.stop('collector');
  await home.stop('core');
  home.launch('core');
  home.launch('collector');
  await until('el núcleo', async () => { try { await now(home); } catch (x) { return String(x).includes('503'); } });
  await until('la de tinta', () => home.request('viewer', 'GET', '/devices/printer'));
  await home.session(page.context(), 'viewer');
  await go(page, home, '/devices/connectors');
  await expect(page.getByRole('status').filter({ hasText: 'de la impresora 3D' })).toBeVisible();
  await expect(page.getByText('magenta')).toBeVisible();
  // and without the device in the inventory
  const id = (await home.request('admin', 'GET', '/devices')).data.find((e: any) => e.type === 'printer3d').id;
  await home.request('admin', 'POST', `/devices/${id}/retirement`);
  await page.reload();
  await expect(page.getByText('No hay impresora 3D en el inventario')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
  await home.request('admin', 'DELETE', `/devices/${id}/retirement`);
  home.configure();
  await home.stop('collector');
  home.launch('collector');
  await until('que vuelva', async () => (await now(home)).online, 60_000);
});
