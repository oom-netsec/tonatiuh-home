// Product 0.2: «Pared» with each house's floor plan. Background per floor, import, dragging devices and the empty state.
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

// A 2×1 pixel PNG, without metadata.
const PNG = Buffer.from('89504e470d0a1a0a0000000d4948445200000002000000010806000000f4227f8a0000000e49444154789c63f8cfc00042ff010ff903fd851199760000000049454e44ae426082', 'hex');
const upload = (page: Page, name: string, mimeType: string, buffer: Buffer) => page.locator('input[type=file][accept*="image/png"]').setInputFiles({ name: name, mimeType, buffer });
const brand = (page: Page, name: string) => page.getByRole('button', { name: `Mover ${name}` });
const center = async (page: Page, name: string) => { const b = (await brand(page, name).locator('circle').boundingBox())!; return [b.x + b.width / 2, b.y + b.height / 2] as const; };

test('fondo: un PNG se sube y se pinta debajo de los cuartos; lo grande o de otro tipo no sale del navegador; se quita', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  await expect(page.getByText('Sin fondo')).toBeVisible();
  let uploads = 0;
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith('/background')) uploads++; });
  await upload(page, 'large.png', 'image/png', Buffer.alloc(2 * 1024 * 1024 + 1));
  await expect(page.getByRole('alert')).toHaveText('La imagen pasa de 2 MB.');
  await upload(page, 'notes.gif', 'image/gif', Buffer.from('GIF89a'));
  await expect(page.getByRole('alert')).toHaveText('Solo PNG, JPEG o SVG.');
  expect(uploads).toBe(0);
  await upload(page, 'floor.png', 'image/png', PNG);
  await expect(page.getByText(/Fondo: PNG, 1 KB/)).toBeVisible();
  const img = page.locator('.editor svg image.depth');
  await expect(img).toHaveAttribute('href', /\/api\/v1\/home\/floors\/pb\/background\?v=/);
  expect(await page.evaluate(async (u) => (await fetch(u)).headers.get('content-type'), (await img.getAttribute('href'))!)).toBe('image/png');
  // Below the rooms: it comes first in the drawing.
  expect(await page.locator('.editor svg').evaluate((s) => [...s.children].findIndex((x) => x.matches('image.depth')) < [...s.children].findIndex((x) => x.matches('polygon.room')))).toBe(true);
  await page.getByRole('button', { name: 'Quitar fondo' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar fondo' }).click();
  await expect(page.getByText('Sin fondo')).toBeVisible();
  await expect(img).toHaveCount(0);
});

test('un archivo que dice PNG pero no lo es: el servidor lo rechaza y se dice', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  await upload(page, 'false.png', 'image/png', Buffer.from('esto no es una imagen'));
  await expect(page.getByRole('alert')).toHaveText('Solo PNG, JPEG o SVG');
});

test('arrastrar: el equipo se mueve con el ratón y se guarda al soltar; con el teclado, tras una pausa', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  const [x, y] = await center(page, 'Módem');
  const asks = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/devices/${uid(1)}/location`));
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 60, y + 40, { steps: 6 });
  await page.mouse.up();
  const l = (await asks).postDataJSON();
  expect(l.floor).toBe('pb');
  expect([l.x % 5, l.y % 5]).toEqual([0, 0]);
  const [x2, y2] = await center(page, 'Módem');
  expect(Math.abs(x2 - x - 60)).toBeLessThan(8);
  expect(Math.abs(y2 - y - 40)).toBeLessThan(8);
  // Keyboard: ← moves closer to the street (further along); several keys, a single save.
  let set = 0;
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith(`/devices/${uid(1)}/location`)) set++; });
  await brand(page, 'Módem').focus();
  const other = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/devices/${uid(1)}/location`));
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowLeft');
  expect((await other).postDataJSON().y).toBe(Math.min(l.y + 30, 1000));
  await page.waitForTimeout(900);
  expect(set).toBe(1);
});

test('poner desde la bandeja: se elige el equipo y se toca el plano', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  const row = page.locator('.tray li', { hasText: 'Foco del pasillo' });
  await row.getByRole('button', { name: 'Poner en el plano' }).click();
  await expect(page.getByText('Toca el plano donde está.')).toBeVisible();
  const asks = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/devices/${uid(28)}/location`));
  const b = (await page.locator('.editor svg').boundingBox())!;
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  expect((await asks).postDataJSON()).toMatchObject({ floor: 'pb' });
  await expect(brand(page, 'Foco del pasillo')).toBeVisible();
  await expect(page.locator('.tray li', { hasText: 'Foco del pasillo' })).toHaveCount(0);
});

test('importar: un JSON que no es plano se dice; uno bueno cambia los pisos', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  const file = page.locator('input[type=file][accept*="json"]');
  await file.setInputFiles({ name: 'x.json', mimeType: 'application/json', buffer: Buffer.from('{no') });
  await expect(page.getByRole('alert')).toHaveText('Ese archivo no es un plano: se espera el JSON de los pisos.');
  const floors = [{ id: 'unico', title: 'Departamento', heightCm: 250, wallSegments: [], rooms: [{ name: 'Estancia', x: 0, y: 0, width: 600, depth: 900 }] }];
  const asks = page.waitForRequest((r) => r.url().endsWith('/home/floors/import'));
  await file.setInputFiles({ name: 'home.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(floors)) });
  await page.getByRole('dialog').getByRole('button', { name: 'Importar plano' }).click();
  expect((await asks).postDataJSON()).toEqual(floors);
  await expect(page.locator('.warning', { hasText: 'Plano importado: 1 piso.' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
  await expect(page.locator('.editor polygon[data-room="Estancia"]')).toHaveCount(1);
});

test('sin plano: la portada y la pantalla del plano dicen cómo poner uno', async ({ page, home }) => {
  await home.sim({ noFloorPlan: true });
  await login(page, home);
  await go(page, home, '/');
  await expect(page.getByText('Todavía no hay plano de la casa.')).toBeVisible();
  await page.getByRole('link', { name: 'Poner el plano' }).click();
  await expect(page.getByRole('heading', { name: 'Todavía no hay plano de la casa' })).toBeVisible();
  await expect(page.getByText(/importa el plano/)).toBeVisible();
});

test('el lector ve el plano, pero no sube, no importa ni arrastra', async ({ page, home }) => {
  await login(page, home, 'viewer');
  await go(page, home, '/settings/floor-plan');
  await expect(page.locator('.editor svg')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Módem' })).toBeVisible();
  for (const n of ['Subir fondo', 'Importar plano', 'Mover Módem']) await expect(page.getByText(n, { exact: true }).or(page.getByRole('button', { name: n }))).toHaveCount(0);
  await expect(page.locator('.tray')).toHaveCount(0);
});

test('desde cero: crear el primer piso con sus medidas, editarlo y quitarlo; el fondo se estira a su medida', async ({ page, home }) => {
  await home.sim({ noFloorPlan: true });
  await login(page, home);
  await go(page, home, '/settings/floor-plan');
  await page.getByRole('button', { name: 'Crear el primer piso' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre del piso').fill('Departamento');
  await d.getByLabel('Ancho (cm)').fill('50');
  await d.getByLabel('Fondo (cm)').fill('1200');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(d.getByRole('alert')).toHaveText('Ancho y fondo en cm enteros, de 100 a 100000.');
  await d.getByLabel('Ancho (cm)').fill('800');
  const asks = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/home/floors'));
  await d.getByRole('button', { name: 'Crear piso' }).click();
  expect((await asks).postDataJSON()).toEqual({ title: 'Departamento', order: 0, widthCm: 800, depthCm: 1200 });
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
  await upload(page, 'floor.png', 'image/png', PNG);
  const img = page.locator('.editor svg image.depth');
  await expect(img).toHaveAttribute('width', '1200');
  await expect(img).toHaveAttribute('height', '800');
  // Another floor, smaller: its background, at its size and not the lot's.
  await page.getByRole('button', { name: 'Nuevo piso' }).click();
  await d.getByLabel('Nombre del piso').fill('Azotea');
  await d.getByLabel('Ancho (cm)').fill('400');
  await d.getByLabel('Fondo (cm)').fill('600');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Azotea' })).toHaveAttribute('aria-pressed', 'true');
  await upload(page, 'azotea.png', 'image/png', PNG);
  await expect(img).toHaveAttribute('width', '600');
  await expect(img).toHaveAttribute('x', '600'); // against the back of the lot: the street is on the left
  await page.getByRole('button', { name: 'Editar piso' }).click();
  await d.getByLabel('Nombre del piso').fill('Terraza');
  await d.getByRole('button', { name: 'Guardar piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento', 'Terraza']);
  await page.getByRole('button', { name: 'Quitar piso' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
});

test('hasta 8 pisos: el noveno no se ofrece', async ({ page, home }) => {
  await login(page, home);
  for (let i = 0; i < 6; i++) await page.evaluate(async (n) => fetch('/api/v1/home/floors', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ title: `Piso ${n}`, widthCm: 500, depthCm: 500 }) }), i + 3);
  await go(page, home, '/settings/floor-plan');
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveCount(8);
  await expect(page.getByRole('button', { name: 'Nuevo piso' })).toBeDisabled();
});
