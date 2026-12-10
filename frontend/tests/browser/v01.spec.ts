// Producto 0.1: asistente de primer arranque, «En tu red», informe del proveedor y salud del host.
import type { Page } from '@playwright/test';
import { login, expect, go, test, type Home } from './base';

const openWizard = async (page: Page, home: Home) => {
  await home.sim({ firstRun: true });
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(`${home.base}/`);
  await expect(page).toHaveURL(/\/first-run$/);
};
const code = async (page: Page, c: string) => { await page.getByLabel('Código de un uso').fill(c); await page.getByRole('button', { name: 'Seguir' }).click(); };

test('asistente: sin sesión y con el primer arranque pendiente, se abre solo; un código malo no pasa', async ({ page, home }) => {
  await openWizard(page, home);
  await code(page, 'ZZZZ9999');
  await expect(page.getByRole('alert')).toHaveText('Ese código no es');
  await expect(page.getByLabel('Código de un uso')).toBeVisible();
});

test('asistente: al quinto código malo, el tope lo dice', async ({ page, home }) => {
  await openWizard(page, home);
  for (let i = 0; i < 5; i++) { await code(page, `ZZZZ999${i}`); await expect(page.getByRole('alert')).toHaveText('Ese código no es'); }
  await code(page, 'ABCD2345');
  await expect(page.getByRole('alert')).toHaveText(/^Demasiados intentos: espera 15 min/);
});

test('asistente: de principio a fin, con la huella de la CA al final', async ({ page, home }) => {
  await openWizard(page, home);
  await code(page, 'abcd2345');
  await page.getByRole('radio', { name: 'English' }).check();
  await expect(page.getByRole('heading', { name: 'First start' })).toBeVisible();
  await page.getByRole('radio', { name: 'Español' }).check();
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Usuario').fill('home');
  await page.getByLabel('Contraseña', { exact: true }).fill('cuts');
  await page.getByLabel('Repite la contraseña').fill('cuts');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await expect(page.getByRole('alert')).toHaveText('La contraseña lleva al menos 12 caracteres.');
  await page.getByLabel('Contraseña', { exact: true }).fill('long-a-password');
  await page.getByLabel('Repite la contraseña').fill('long-a-password');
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
  const request = page.waitForRequest((r) => r.url().endsWith('/first-run/finish'));
  await page.getByRole('button', { name: 'Terminar' }).click();
  const b = (await request).postDataJSON();
  expect(b).toMatchObject({ language: 'es', admin: { user: 'home', password: 'long-a-password' }, pin: '246810', speed: false, provider: 'Internet de Ejemplo' });
  expect(b.token).toHaveLength(48);
  expect(b).not.toHaveProperty('home');
  await expect(page.getByText('0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'.match(/.{2}/g)!.join(':'))).toBeVisible();
  await page.getByRole('link', { name: 'Entrar' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
});

test('asistente: ya hecho, no se vuelve a abrir', async ({ page, home }) => {
  await page.goto(`${home.base}/first-run`);
  await expect(page.getByRole('heading', { name: 'Tonatiuh ya está listo' })).toBeVisible();
  await expect(page.getByLabel('Código de un uso')).toHaveCount(0);
});

test('En tu red: lo visto, con lo que falta por aprobar, y «Aprobar todos»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/on-your-network');
  await expect(page.getByRole('heading', { name: 'En tu red', level: 1 })).toBeVisible();
  const row = page.locator('tbody tr', { hasText: '00:00:5e:00:53:5a' });
  await expect(row).toContainText('192.0.2.88');
  await expect(row).toContainText('Por aprobar');
  await page.getByRole('button', { name: 'Aprobar todos' }).click();
  await expect(page.locator('.warning', { hasText: '2 aprobados' })).toBeVisible();
  await expect(page.locator('tbody tr', { hasText: 'Por aprobar' })).toHaveCount(0);
});

test('En tu red: es la portada cuando el inventario está vacío', async ({ page, home }) => {
  await home.sim({ noInventory: true });
  await login(page, home);
  await go(page, home, '/');
  await expect(page.getByRole('heading', { name: 'En tu red', level: 1 })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aprobar todos' })).toBeVisible();
});

test('En tu red: el lector la ve, pero no aprueba', async ({ page, home }) => {
  await login(page, home, 'viewer');
  await go(page, home, '/devices/on-your-network');
  await expect(page.locator('tbody tr').first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aprobar todos' })).toHaveCount(0);
});

test('informe del proveedor: con el nombre que puso el usuario', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/provider');
  await expect(page.getByRole('heading', { name: 'Internet de Ejemplo', level: 1 })).toBeVisible();
  await expect(page.getByRole('columnheader', { name: 'Por el proveedor' }).first()).toBeVisible();
});

test('salud: el servidor que no es Raspberry no habla de voltaje', async ({ page, home }) => {
  await home.sim({ host: { isRaspberryPi: false } });
  await login(page, home);
  await go(page, home, '/operations');
  const h = page.locator('.host');
  await expect(h).toContainText('38 %');
  await expect(h).not.toContainText(/voltaje/i);
});

test('sin GitHub en Aparatos', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors');
  await expect(page.getByRole('heading', { name: 'GitHub' })).toHaveCount(0);
});
