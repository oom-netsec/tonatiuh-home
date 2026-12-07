// Producto 0.2 con los servicios de verdad: «Agregar aparato» (probar contra la impresora de ensayo) y el plano desde cero.
import { expect, ir, test } from './base';

// Un PNG de 2×1 píxeles, sin metadatos.
const PNG = Buffer.from('89504e470d0a1a0a0000000d4948445200000002000000010806000000f4227f8a0000000e49444154789c63f8cfc00042ff010ff903fd851199760000000049454e44ae426082', 'hex');

test('agregar aparato: el núcleo da los tipos, prueba contra la impresora de ensayo sin guardar, y lo malo se dice', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/aparatos/agregar');
  await page.getByRole('button', { name: /IPP/ }).click();
  const url = page.getByLabel(/^URL IPP de la impresora/);
  await url.fill('http://192.0.2.76:631/ipp/print');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible({ timeout: 40_000 });
  await url.fill('http://192.0.2.99:631/ipp/print'); // nadie contesta ahí
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.locator('.probar [role=alert]')).toContainText('No pudo leer', { timeout: 40_000 });
  // Probar no guarda nada.
  expect((await casa.pedir('admin', 'GET', '/conectores/bloques')).some((b: any) => b.campos?.['impresora.url'] === 'http://192.0.2.99:631/ipp/print')).toBe(false);
});

test('plano desde cero: crear un piso, subirle fondo (servido solo con sesión) y poner un equipo', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/ajustes/plano');
  await page.getByRole('button', { name: /Nuevo piso|Crear el primer piso/ }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Nombre del piso').fill('Azotea de ensayo');
  await d.getByLabel('Ancho (cm)').fill('500');
  await d.getByLabel('Fondo (cm)').fill('700');
  await d.getByRole('button', { name: 'Crear piso' }).click();
  await expect(page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Azotea de ensayo' })).toHaveAttribute('aria-pressed', 'true');
  await page.locator('input[type=file][accept*="image/png"]').setInputFiles({ name: 'azotea.png', mimeType: 'image/png', buffer: PNG });
  const img = page.locator('.editor svg image.fondo');
  await expect(img).toHaveAttribute('width', '700');
  const href = (await img.getAttribute('href'))!;
  expect(await page.evaluate(async (u) => { const r = await fetch(u); return [r.status, r.headers.get('content-type')]; }, href)).toEqual([200, 'image/png']);
  expect((await fetch(casa.base + href)).status).toBe(401); // sin sesión, nada
  // Un equipo sin lugar, al plano.
  const fila = page.locator('.bandeja li').first(), nombre = (await fila.locator('span').textContent())!;
  await fila.getByRole('button', { name: 'Poner en el plano' }).click();
  const b = (await page.locator('.editor svg').boundingBox())!;
  const pide = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/lugar'));
  await page.mouse.click(b.x + b.width * 0.75, b.y + b.height / 2);
  expect((await pide).status()).toBe(200);
  await expect(page.getByRole('button', { name: `Mover ${nombre}` })).toBeVisible();
});

test('otro destino: el núcleo no manda las contraseñas guardadas a otra IP, y la pantalla las pide de nuevo', async ({ page, casa }) => {
  const b = (await casa.pedir('admin', 'GET', '/conectores/bloques')).find((x: any) => x.id === 'cisco-ios');
  expect(b?.secretos.SW_USUARIO).toBe(true); // el bloque del switch, migrado de recolector.json con sus secretos
  const r = await casa.pedir('admin', 'POST', '/conectores/cisco-ios/probar', { campos: { ...b.campos, 'switch.host': '192.0.2.99' } }).then(() => 'contestó 200', (x: Error) => x.message);
  expect(r).toMatch(/: 400 .*"codigo":"otro_destino"/);
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/aparatos/agregar?conector=cisco-ios');
  await page.getByLabel(/^IP del switch/).fill('192.0.2.99');
  await expect(page.getByText(/Cambió adónde se conecta/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
});
