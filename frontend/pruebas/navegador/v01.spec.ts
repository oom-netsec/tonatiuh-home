// Producto 0.1: asistente de primer arranque, «En tu red», informe del proveedor y salud del host.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, type Casa } from './base';

const abrirAsistente = async (page: Page, casa: Casa) => {
  await casa.sim({ primerArranque: true });
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(`${casa.base}/`);
  await expect(page).toHaveURL(/\/primer-arranque$/);
};
const codigo = async (page: Page, c: string) => { await page.getByLabel('Código de un uso').fill(c); await page.getByRole('button', { name: 'Seguir' }).click(); };

test('asistente: sin sesión y con el primer arranque pendiente, se abre solo; un código malo no pasa', async ({ page, casa }) => {
  await abrirAsistente(page, casa);
  await codigo(page, 'ZZZZ9999');
  await expect(page.getByRole('alert')).toHaveText('Ese código no es');
  await expect(page.getByLabel('Código de un uso')).toBeVisible();
});

test('asistente: al quinto código malo, el tope lo dice', async ({ page, casa }) => {
  await abrirAsistente(page, casa);
  for (let i = 0; i < 5; i++) { await codigo(page, `ZZZZ999${i}`); await expect(page.getByRole('alert')).toHaveText('Ese código no es'); }
  await codigo(page, 'ABCD2345');
  await expect(page.getByRole('alert')).toHaveText('Demasiados intentos: espera 900 s');
});

test('asistente: de principio a fin, con la huella de la CA al final', async ({ page, casa }) => {
  await abrirAsistente(page, casa);
  await codigo(page, 'abcd2345');
  await page.getByRole('radio', { name: 'English' }).check();
  await expect(page.getByRole('heading', { name: 'First start' })).toBeVisible();
  await page.getByRole('radio', { name: 'Español' }).check();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Usuario').fill('casa');
  await page.getByLabel('Contraseña', { exact: true }).fill('corta');
  await page.getByLabel('Repite la contraseña').fill('corta');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.getByRole('alert')).toHaveText('La contraseña lleva al menos 12 caracteres.');
  await page.getByLabel('Contraseña', { exact: true }).fill('una-contrasena-larga');
  await page.getByLabel('Repite la contraseña').fill('una-contrasena-larga');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('PIN', { exact: true }).fill('12345');
  await page.getByLabel('Repite el PIN').fill('12345');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.getByRole('alert')).toHaveText('El PIN lleva de 6 a 8 cifras.');
  await page.getByLabel('PIN', { exact: true }).fill('246810');
  await page.getByLabel('Repite el PIN').fill('246810');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.getByText('speed.cloudflare.com')).toBeVisible();
  await expect(page.getByRole('checkbox', { name: 'Medir la velocidad de internet' })).toBeChecked();
  await page.getByRole('checkbox', { name: 'Medir la velocidad de internet' }).uncheck();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Proveedor de internet').fill('Internet de Ejemplo');
  const pedido = page.waitForRequest((r) => r.url().endsWith('/primer-arranque/terminar'));
  await page.getByRole('button', { name: 'Terminar' }).click();
  const b = (await pedido).postDataJSON();
  expect(b).toMatchObject({ idioma: 'es', admin: { usuario: 'casa', contrasena: 'una-contrasena-larga' }, pin: '246810', velocidad: false, proveedor: 'Internet de Ejemplo' });
  expect(b.ficha).toHaveLength(48);
  expect(b).not.toHaveProperty('casa');
  await expect(page.getByText('0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'.match(/.{2}/g)!.join(':'))).toBeVisible();
  await page.getByRole('link', { name: 'Entrar' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
});

test('asistente: ya hecho, no se vuelve a abrir', async ({ page, casa }) => {
  await page.goto(`${casa.base}/primer-arranque`);
  await expect(page.getByRole('heading', { name: 'Tonatiuh ya está listo' })).toBeVisible();
  await expect(page.getByLabel('Código de un uso')).toHaveCount(0);
});

test('En tu red: lo visto, con lo que falta por aprobar, y «Aprobar todos»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/en-tu-red');
  await expect(page.getByRole('heading', { name: 'En tu red', level: 1 })).toBeVisible();
  const fila = page.locator('tbody tr', { hasText: '00:00:5e:00:53:5a' });
  await expect(fila).toContainText('192.0.2.88');
  await expect(fila).toContainText('Por aprobar');
  await page.getByRole('button', { name: 'Aprobar todos' }).click();
  await expect(page.locator('.aviso', { hasText: '2 aprobados' })).toBeVisible();
  await expect(page.locator('tbody tr', { hasText: 'Por aprobar' })).toHaveCount(0);
});

test('En tu red: es la portada cuando el inventario está vacío', async ({ page, casa }) => {
  await casa.sim({ sinInventario: true });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await expect(page.getByRole('heading', { name: 'En tu red', level: 1 })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aprobar todos' })).toBeVisible();
});

test('En tu red: el lector la ve, pero no aprueba', async ({ page, casa }) => {
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/equipos/en-tu-red');
  await expect(page.locator('tbody tr').first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aprobar todos' })).toHaveCount(0);
});

test('informe del proveedor: con el nombre que puso el usuario', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/proveedor');
  await expect(page.getByRole('heading', { name: 'Internet de Ejemplo', level: 1 })).toBeVisible();
  await expect(page.getByRole('columnheader', { name: 'Por el proveedor' }).first()).toBeVisible();
});

test('salud: el servidor que no es Raspberry no habla de voltaje', async ({ page, casa }) => {
  await casa.sim({ host: { esRaspberry: false } });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  const h = page.locator('.host');
  await expect(h).toContainText('38 %');
  await expect(h).not.toContainText(/voltaje/i);
});

test('sin GitHub en Aparatos', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.getByRole('heading', { name: 'GitHub' })).toHaveCount(0);
});
