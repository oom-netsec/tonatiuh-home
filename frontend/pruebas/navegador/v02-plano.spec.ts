// Producto 0.2: «Pared» con el plano de cada casa. Fondo por piso, importar, arrastrar equipos y el estado vacío.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

// Un PNG de 2×1 píxeles, sin metadatos.
const PNG = Buffer.from('89504e470d0a1a0a0000000d4948445200000002000000010806000000f4227f8a0000000e49444154789c63f8cfc00042ff010ff903fd851199760000000049454e44ae426082', 'hex');
const subir = (page: Page, nombre: string, mimeType: string, buffer: Buffer) => page.locator('input[type=file][accept*="image/png"]').setInputFiles({ name: nombre, mimeType, buffer });
const marca = (page: Page, nombre: string) => page.getByRole('button', { name: `Mover ${nombre}` });
const centro = async (page: Page, nombre: string) => { const b = (await marca(page, nombre).locator('circle').boundingBox())!; return [b.x + b.width / 2, b.y + b.height / 2] as const; };

test('fondo: un PNG se sube y se pinta debajo de los cuartos; lo grande o de otro tipo no sale del navegador; se quita', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  await expect(page.getByText('Sin fondo')).toBeVisible();
  let subidas = 0;
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith('/fondo')) subidas++; });
  await subir(page, 'grande.png', 'image/png', Buffer.alloc(2 * 1024 * 1024 + 1));
  await expect(page.getByRole('alert')).toHaveText('La imagen pasa de 2 MB.');
  await subir(page, 'notas.gif', 'image/gif', Buffer.from('GIF89a'));
  await expect(page.getByRole('alert')).toHaveText('Solo PNG, JPEG o SVG.');
  expect(subidas).toBe(0);
  await subir(page, 'piso.png', 'image/png', PNG);
  await expect(page.getByText(/Fondo: PNG, 1 KB/)).toBeVisible();
  const img = page.locator('.editor svg image.fondo');
  await expect(img).toHaveAttribute('href', /\/api\/v1\/casa\/pisos\/pb\/fondo\?v=/);
  expect(await page.evaluate(async (u) => (await fetch(u)).headers.get('content-type'), (await img.getAttribute('href'))!)).toBe('image/png');
  // Debajo de los cuartos: va antes en el dibujo.
  expect(await page.locator('.editor svg').evaluate((s) => [...s.children].findIndex((x) => x.matches('image.fondo')) < [...s.children].findIndex((x) => x.matches('polygon.cuarto')))).toBe(true);
  await page.getByRole('button', { name: 'Quitar fondo' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar fondo' }).click();
  await expect(page.getByText('Sin fondo')).toBeVisible();
  await expect(img).toHaveCount(0);
});

test('un archivo que dice PNG pero no lo es: el servidor lo rechaza y se dice', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  await subir(page, 'falso.png', 'image/png', Buffer.from('esto no es una imagen'));
  await expect(page.getByRole('alert')).toHaveText('Solo PNG, JPEG o SVG');
});

test('arrastrar: el equipo se mueve con el ratón y se guarda al soltar; con el teclado, tras una pausa', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  const [x, y] = await centro(page, 'Módem');
  const pide = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/equipos/${uid(1)}/lugar`));
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 60, y + 40, { steps: 6 });
  await page.mouse.up();
  const l = (await pide).postDataJSON();
  expect(l.piso).toBe('pb');
  expect([l.x % 5, l.y % 5]).toEqual([0, 0]);
  const [x2, y2] = await centro(page, 'Módem');
  expect(Math.abs(x2 - x - 60)).toBeLessThan(8);
  expect(Math.abs(y2 - y - 40)).toBeLessThan(8);
  // Teclado: ← acerca a la calle (más a lo largo); varias teclas, un solo guardado.
  let puestos = 0;
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith(`/equipos/${uid(1)}/lugar`)) puestos++; });
  await marca(page, 'Módem').focus();
  const otra = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/equipos/${uid(1)}/lugar`));
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowLeft');
  expect((await otra).postDataJSON().y).toBe(Math.min(l.y + 30, 1000));
  await page.waitForTimeout(900);
  expect(puestos).toBe(1);
});

test('poner desde la bandeja: se elige el equipo y se toca el plano', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  const fila = page.locator('.bandeja li', { hasText: 'Foco del pasillo' });
  await fila.getByRole('button', { name: 'Poner en el plano' }).click();
  await expect(page.getByText('Toca el plano donde está.')).toBeVisible();
  const pide = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith(`/equipos/${uid(28)}/lugar`));
  const b = (await page.locator('.editor svg').boundingBox())!;
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  expect((await pide).postDataJSON()).toMatchObject({ piso: 'pb' });
  await expect(marca(page, 'Foco del pasillo')).toBeVisible();
  await expect(page.locator('.bandeja li', { hasText: 'Foco del pasillo' })).toHaveCount(0);
});

test('importar: un JSON que no es plano se dice; uno bueno cambia los pisos', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  const archivo = page.locator('input[type=file][accept*="json"]');
  await archivo.setInputFiles({ name: 'x.json', mimeType: 'application/json', buffer: Buffer.from('{no') });
  await expect(page.getByRole('alert')).toHaveText('Ese archivo no es un plano: se espera el JSON de los pisos.');
  const pisos = [{ id: 'unico', titulo: 'Departamento', alturaCm: 250, muros: [], cuartos: [{ nombre: 'Estancia', x: 0, y: 0, ancho: 600, fondo: 900 }] }];
  const pide = page.waitForRequest((r) => r.url().endsWith('/casa/pisos/importar'));
  await archivo.setInputFiles({ name: 'casa.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(pisos)) });
  await page.getByRole('dialog').getByRole('button', { name: 'Importar plano' }).click();
  expect((await pide).postDataJSON()).toEqual(pisos);
  await expect(page.locator('.aviso', { hasText: 'Plano importado: 1 piso.' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
  await expect(page.locator('.editor polygon[data-cuarto="Estancia"]')).toHaveCount(1);
});

test('sin plano: la portada y la pantalla del plano dicen cómo poner uno', async ({ page, casa }) => {
  await casa.sim({ sinPlano: true });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await expect(page.getByText('Todavía no hay plano de la casa.')).toBeVisible();
  await page.getByRole('link', { name: 'Poner el plano' }).click();
  await expect(page.getByRole('heading', { name: 'Todavía no hay plano de la casa' })).toBeVisible();
  await expect(page.getByText(/importa el plano/)).toBeVisible();
});

test('el lector ve el plano, pero no sube, no importa ni arrastra', async ({ page, casa }) => {
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/ajustes/plano');
  await expect(page.locator('.editor svg')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Módem' })).toBeVisible();
  for (const n of ['Subir fondo', 'Importar plano', 'Mover Módem']) await expect(page.getByText(n, { exact: true }).or(page.getByRole('button', { name: n }))).toHaveCount(0);
  await expect(page.locator('.bandeja')).toHaveCount(0);
});

test('desde cero: crear el primer piso con sus medidas, editarlo y quitarlo; el fondo se estira a su medida', async ({ page, casa }) => {
  await casa.sim({ sinPlano: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/plano');
  await page.getByRole('button', { name: 'Crear el primer piso' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre del piso').fill('Departamento');
  await d.getByLabel('Ancho (cm)').fill('50');
  await d.getByLabel('Fondo (cm)').fill('1200');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(d.getByRole('alert')).toHaveText('Ancho y fondo en cm enteros, de 100 a 100000.');
  await d.getByLabel('Ancho (cm)').fill('800');
  const pide = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/casa/pisos'));
  await d.getByRole('button', { name: 'Crear piso' }).click();
  expect((await pide).postDataJSON()).toEqual({ titulo: 'Departamento', orden: 0, anchoCm: 800, fondoCm: 1200 });
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
  await subir(page, 'piso.png', 'image/png', PNG);
  const img = page.locator('.editor svg image.fondo');
  await expect(img).toHaveAttribute('width', '1200');
  await expect(img).toHaveAttribute('height', '800');
  // Otro piso, más chico: su fondo, a su medida y no a la del terreno.
  await page.getByRole('button', { name: 'Nuevo piso' }).click();
  await d.getByLabel('Nombre del piso').fill('Azotea');
  await d.getByLabel('Ancho (cm)').fill('400');
  await d.getByLabel('Fondo (cm)').fill('600');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Azotea' })).toHaveAttribute('aria-pressed', 'true');
  await subir(page, 'azotea.png', 'image/png', PNG);
  await expect(img).toHaveAttribute('width', '600');
  await expect(img).toHaveAttribute('x', '600'); // pegado al fondo del terreno: la calle queda a la izquierda
  await page.getByRole('button', { name: 'Editar piso' }).click();
  await d.getByLabel('Nombre del piso').fill('Terraza');
  await d.getByRole('button', { name: 'Guardar piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento', 'Terraza']);
  await page.getByRole('button', { name: 'Quitar piso' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveText(['Departamento']);
});

test('hasta 8 pisos: el noveno no se ofrece', async ({ page, casa }) => {
  await entrar(page, casa);
  for (let i = 0; i < 6; i++) await page.evaluate(async (n) => fetch('/api/v1/casa/pisos', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ titulo: `Piso ${n}`, anchoCm: 500, fondoCm: 500 }) }), i + 3);
  await ir(page, casa, '/ajustes/plano');
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button')).toHaveCount(8);
  await expect(page.getByRole('button', { name: 'Nuevo piso' })).toBeDisabled();
});
