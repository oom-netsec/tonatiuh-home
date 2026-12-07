// Producto 0.2: «Agregar aparato» (solo lectura). Campos por tipo, secretos que nunca vuelven, probar y guardar.
import { entrar, expect, ir, test } from './base';

test('agregar: se elige el tipo, se llenan sus campos y secretos, se prueba y se guarda', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  await page.getByRole('link', { name: 'Agregar aparato' }).click();
  await expect(page.getByRole('heading', { name: 'Agregar aparato', level: 1 })).toBeVisible();
  await page.getByRole('button', { name: /Cisco · Catalyst 9800/ }).click();
  const url = page.getByLabel(/URL de RESTCONF/), huella = page.getByLabel(/Huella SHA-256 del certificado/);
  await url.fill('ftp://192.0.2.2');
  await expect(page.getByText('Una dirección que empiece con http o https')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
  await url.fill('https://192.0.2.2/restconf/data/');
  await huella.fill('ab'.repeat(32));
  await page.getByLabel(/Contraseña del controlador/).fill('de-ensayo');
  const pide = page.waitForRequest((r) => r.url().endsWith('/conectores/cisco-ewc/probar'));
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  expect((await pide).postDataJSON()).toEqual({ campos: { 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.huella': 'ab'.repeat(32) }, secretos: { EWC_CONTRASENA: 'de-ensayo' } });
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible();
  await expect(page.locator('.probar li').first()).toContainText('16');
  const guarda = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/conectores/cisco-ewc/bloque'));
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await guarda;
  await expect(page).toHaveURL(/\/ajustes\/fuentes$/);
  const fila = page.locator('.aparatos li', { hasText: 'cisco-ewc' });
  await expect(fila).toBeVisible();
  // El secreto nunca vuelve: solo «Puesto».
  await fila.getByRole('link', { name: 'Configurar cisco-ewc' }).click();
  await expect(page.getByRole('heading', { name: 'Configurar aparato', level: 1 })).toBeVisible();
  await expect(page.getByLabel(/URL de RESTCONF/)).toHaveValue('https://192.0.2.2/restconf/data/');
  await expect(page.locator('.secreto', { hasText: 'Contraseña del controlador' })).toContainText('Puesto');
  await expect(page.locator('input[type=password]')).toHaveCount(1); // el usuario del controlador, que no se puso
  expect(await page.content()).not.toContain('de-ensayo');
});

test('probar: lo que falló se dice, y un cambio deja vieja la prueba', async ({ page, casa }) => {
  await casa.sim({ pruebaMal: 'No contestó en 5 s' });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos/agregar');
  await page.getByRole('button', { name: /IPP/ }).click();
  await page.getByLabel(/^IP de la impresora/).fill('192.0.2.76');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.getByRole('alert')).toHaveText('No pudo leer: No contestó en 5 s');
  await page.getByLabel(/^IP de la impresora/).fill('192.0.2.77');
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByText('Sin probar')).toBeVisible();
});

test('editar: un secreto puesto se cambia; quitar uno obligatorio no deja guardar; lo que no se toca no viaja', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos/agregar?conector=cisco-ios');
  await expect(page.getByLabel(/^IP del switch/)).toHaveValue('192.0.2.12');
  await page.locator('.secreto', { hasText: 'Clave de autenticación SNMPv3' }).getByRole('button', { name: 'Cambiar' }).click();
  await page.getByLabel(/Clave de autenticación SNMPv3/).fill('nueva-clave');
  await page.locator('.secreto', { hasText: 'Clave de privacidad SNMPv3' }).getByRole('button', { name: 'Quitar' }).click();
  await expect(page.locator('.secreto', { hasText: 'Clave de privacidad SNMPv3' })).toContainText('Se quitará al guardar');
  await expect(page.getByRole('button', { name: 'Guardar', exact: true })).toBeDisabled(); // sin un secreto obligatorio, el bloque queda a medias
  await page.locator('.secreto', { hasText: 'Clave de privacidad SNMPv3' }).getByRole('button', { name: 'Deshacer' }).click();
  const guarda = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/conectores/cisco-ios/bloque'));
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  expect((await guarda).postDataJSON()).toEqual({ campos: { 'switch.host': '192.0.2.12' }, secretos: { SW_AUTH: 'nueva-clave' } });
});

test('quitar un aparato configurado lo borra, con confirmación', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos/agregar?conector=ipp');
  await page.getByRole('button', { name: 'Quitar este aparato' }).click();
  const borra = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().endsWith('/conectores/ipp/bloque'));
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar' }).click();
  await borra;
  await expect(page).toHaveURL(/\/ajustes\/fuentes$/);
  await expect(page.locator('.aparatos li', { hasText: 'ipp' })).toHaveCount(0);
});

test('el lector no agrega ni configura', async ({ page, casa }) => {
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.getByRole('link', { name: 'Agregar aparato' })).toHaveCount(0);
  await ir(page, casa, '/equipos/aparatos/agregar');
  await expect(page.getByText('Solo quien administra agrega o configura aparatos.')).toBeVisible();
  await ir(page, casa, '/ajustes/fuentes');
  await expect(page.locator('.aparatos')).toHaveCount(0);
});

test('en inglés, cada campo con su etiqueta traducida, y lo que se manda usa el nombre de siempre', async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/equipos/aparatos/agregar?conector=ipp');
  await page.getByLabel('Printer IP (optional)').fill('192.0.2.76');
  const pide = page.waitForRequest((r) => r.url().endsWith('/conectores/ipp/probar'));
  await page.getByRole('button', { name: 'Test connection' }).click();
  expect((await pide).postDataJSON().campos).toMatchObject({ 'impresora.ip': '192.0.2.76' });
});

test('otro destino: al cambiar adónde se conecta, las contraseñas guardadas no viajan y hay que escribirlas de nuevo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos/agregar?conector=cisco-ios');
  const ip = page.getByLabel(/^IP del switch/), probar = page.getByRole('button', { name: 'Probar conexión' });
  await expect(page.locator('.secreto', { hasText: 'Usuario SNMPv3 de lectura' })).toContainText('Puesto');
  await ip.fill('192.0.2.13');
  await expect(page.getByText('Cambió adónde se conecta: escribe de nuevo sus contraseñas para este destino.')).toBeVisible();
  await expect(page.locator('.secreto', { hasText: 'Usuario SNMPv3 de lectura' })).not.toContainText('Puesto');
  await expect(probar).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Guardar', exact: true })).toBeDisabled();
  await page.getByLabel(/Usuario SNMPv3 de lectura/).fill('lector');
  await page.getByLabel(/Clave de autenticación SNMPv3/).fill('clave-a');
  await page.getByLabel(/Clave de privacidad SNMPv3/).fill('clave-p');
  const pide = page.waitForRequest((r) => r.url().endsWith('/conectores/cisco-ios/probar'));
  await probar.click();
  expect((await pide).postDataJSON()).toEqual({ campos: { 'switch.host': '192.0.2.13' }, secretos: { SW_USUARIO: 'lector', SW_AUTH: 'clave-a', SW_PRIV: 'clave-p' } });
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible();
  // De regreso al destino guardado, las guardadas valen otra vez.
  await ip.fill('192.0.2.12');
  await expect(page.getByText(/Cambió adónde se conecta/)).toHaveCount(0);
});

test('otro destino sin secretos: el servidor lo rechaza y se dice', async ({ page, casa }) => {
  await entrar(page, casa);
  const r = await page.evaluate(async () => { const x = await fetch('/api/v1/conectores/cisco-ios/probar', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ campos: { 'switch.host': '192.0.2.13' } }) }); return [x.status, (await x.json()).codigo]; });
  expect(r).toEqual([400, 'otro_destino']);
});

test('fuentes: la nota de una fuente sana se ve (sondas midiendo la puerta de enlace), en es y en', async ({ page, casa }) => {
  await casa.sim({ sinInventario: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/fuentes');
  await expect(page.locator('tbody tr', { hasText: 'Vigilancia' })).toContainText('El inventario no tiene equipos que vigilar: se mide la puerta de enlace (192.0.2.1)');
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/ajustes/fuentes');
  await expect(page.locator('tbody tr', { hasText: 'Monitoring' })).toContainText('measuring the default gateway (192.0.2.1)');
});
