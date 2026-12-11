// Product 0.2 with the real services: «Agregar aparato» (testing against the rehearsal printer) and the floor plan from scratch.
import { expect, go, test } from './base';

// A 2×1 pixel PNG, without metadata.
const PNG = Buffer.from('89504e470d0a1a0a0000000d4948445200000002000000010806000000f4227f8a0000000e49444154789c63f8cfc00042ff010ff903fd851199760000000049454e44ae426082', 'hex');

test('agregar aparato: el núcleo da los tipos, prueba contra la impresora de ensayo sin guardar, y lo malo se dice', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/connectors/add');
  // 0.4: through the finder, as a person would.
  await page.getByRole('searchbox', { name: 'Busca la marca o el modelo' }).fill('ipp');
  await page.locator('.results button').first().click();
  await page.getByRole('button', { name: 'Configurar la conexión' }).click();
  const url = page.getByLabel(/^URL IPP de la impresora/);
  await url.fill('http://192.0.2.76:631/ipp/print');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible({ timeout: 40_000 });
  await url.fill('http://192.0.2.99:631/ipp/print'); // nobody answers there
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.locator('.test [role=alert]')).toContainText('No pudo leer', { timeout: 40_000 });
  // Testing saves nothing.
  expect((await home.request('admin', 'GET', '/connectors/blocks')).some((b: any) => b.fields?.['printer.url'] === 'http://192.0.2.99:631/ipp/print')).toBe(false);
});

test('plano desde cero: crear un piso, subirle fondo (servido solo con sesión) y poner un equipo', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/settings/floor-plan');
  await page.getByRole('button', { name: /Nuevo piso|Crear el primer piso/ }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre del piso').fill('Azotea de ensayo');
  await d.getByLabel('Ancho (cm)').fill('500');
  await d.getByLabel('Fondo (cm)').fill('700');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Azotea de ensayo' })).toHaveAttribute('aria-pressed', 'true');
  await page.locator('input[type=file][accept*="image/png"]').setInputFiles({ name: 'azotea.png', mimeType: 'image/png', buffer: PNG });
  const img = page.locator('.editor svg image.depth');
  await expect(img).toHaveAttribute('width', '700');
  const href = (await img.getAttribute('href'))!;
  expect(await page.evaluate(async (u) => { const r = await fetch(u); return [r.status, r.headers.get('content-type')]; }, href)).toEqual([200, 'image/png']);
  expect((await fetch(home.base + href)).status).toBe(401); // no session, nothing
  // A device with no location, onto the floor plan.
  const row = page.locator('.tray li').first(), name = (await row.locator('span').textContent())!;
  await row.getByRole('button', { name: 'Poner en el plano' }).click();
  const b = (await page.locator('.editor svg').boundingBox())!;
  const asks = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/location'));
  await page.mouse.click(b.x + b.width * 0.75, b.y + b.height / 2);
  expect((await asks).status()).toBe(200);
  await expect(page.getByRole('button', { name: `Mover ${name}` })).toBeVisible();
});

test('otro destino: el núcleo no manda las contraseñas guardadas a otra IP, y la pantalla las pide de nuevo', async ({ page, home }) => {
  const b = (await home.request('admin', 'GET', '/connectors/blocks')).find((x: any) => x.id === 'cisco-ios');
  expect(b?.secrets.SW_USER).toBe(true); // the switch block, migrated from collector.json with its secrets
  const r = await home.request('admin', 'POST', '/connectors/cisco-ios/test', { fields: { ...b.fields, 'switch.host': '192.0.2.99' } }).then(() => 'contestó 200', (x: Error) => x.message);
  expect(r).toMatch(/: 400 .*"code":"other_destination"/);
  await home.session(page.context(), 'admin');
  await go(page, home, '/devices/connectors/add?connector=cisco-ios');
  await page.getByLabel(/^IP del switch/).fill('192.0.2.99');
  await expect(page.getByText(/Cambió adónde se conecta/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
});
