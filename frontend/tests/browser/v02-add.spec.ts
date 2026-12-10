// Producto 0.2: «Agregar aparato» (solo lectura). Campos por tipo, secretos que nunca vuelven, probar y guardar.
import { login, expect, go, test } from './base';

test('agregar: se elige el tipo, se llenan sus campos y secretos, se prueba y se guarda', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors');
  await page.getByRole('link', { name: 'Agregar aparato' }).click();
  await expect(page.getByRole('heading', { name: 'Agregar aparato', level: 1 })).toBeVisible();
  await page.getByRole('searchbox', { name: 'Busca la marca o el modelo' }).fill('9800');
  await page.getByRole('button', { name: /Cisco · Controlador inalámbrico integrado Catalyst 9800/ }).click();
  await page.getByRole('button', { name: 'Configurar la conexión' }).click();
  const url = page.getByLabel(/URL de RESTCONF/), fingerprint = page.getByLabel(/Huella SHA-256 del certificado/);
  await url.fill('ftp://192.0.2.2');
  await expect(page.getByText('Una dirección que empiece con http o https')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
  await url.fill('https://192.0.2.2/restconf/data/');
  await fingerprint.fill('ab'.repeat(32));
  await page.getByLabel(/Contraseña del controlador/).fill('rehearsal');
  const asks = page.waitForRequest((r) => r.url().endsWith('/connectors/cisco-ewc/test'));
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  expect((await asks).postDataJSON()).toEqual({ fields: { 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.fingerprint': 'ab'.repeat(32) }, secrets: { EWC_PASSWORD: 'rehearsal' } });
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible();
  await expect(page.locator('.test li').first()).toContainText('16');
  const saves = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/connectors/cisco-ewc/block'));
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await saves;
  await expect(page).toHaveURL(/\/settings\/sources$/);
  const row = page.locator('.devices li', { hasText: 'cisco-ewc' });
  await expect(row).toBeVisible();
  // El secreto nunca vuelve: solo «Puesto».
  await row.getByRole('link', { name: 'Configurar cisco-ewc' }).click();
  await expect(page.getByRole('heading', { name: 'Configurar aparato', level: 1 })).toBeVisible();
  await expect(page.getByLabel(/URL de RESTCONF/)).toHaveValue('https://192.0.2.2/restconf/data/');
  await expect(page.locator('.secret', { hasText: 'Contraseña del controlador' })).toContainText('Puesto');
  await expect(page.locator('input[type=password]')).toHaveCount(1); // el usuario del controlador, que no se puso
  expect(await page.content()).not.toContain('rehearsal');
});

test('probar: lo que falló se dice, y un cambio deja vieja la prueba', async ({ page, home }) => {
  await home.sim({ badTest: 'No contestó en 5 s' });
  await login(page, home);
  await go(page, home, '/devices/connectors/add');
  await page.getByText('Todas las conexiones').click(); // the connector list is still there, under the finder
  await page.locator('.all').getByRole('button', { name: /IPP/ }).click();
  await page.getByLabel(/^IP de la impresora/).fill('192.0.2.76');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.getByRole('alert')).toHaveText('No pudo leer: No contestó en 5 s');
  await page.getByLabel(/^IP de la impresora/).fill('192.0.2.77');
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByText('Sin probar')).toBeVisible();
});

test('editar: un secreto puesto se cambia; quitar uno obligatorio no deja guardar; lo que no se toca no viaja', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors/add?connector=cisco-ios');
  await expect(page.getByLabel(/^IP del switch/)).toHaveValue('192.0.2.12');
  await page.locator('.secret', { hasText: 'Clave de autenticación SNMPv3' }).getByRole('button', { name: 'Cambiar' }).click();
  await page.getByLabel(/Clave de autenticación SNMPv3/).fill('key-new');
  await page.locator('.secret', { hasText: 'Clave de privacidad SNMPv3' }).getByRole('button', { name: 'Quitar' }).click();
  await expect(page.locator('.secret', { hasText: 'Clave de privacidad SNMPv3' })).toContainText('Se quitará al guardar');
  await expect(page.getByRole('button', { name: 'Guardar', exact: true })).toBeDisabled(); // sin un secreto obligatorio, el bloque queda a medias
  await page.locator('.secret', { hasText: 'Clave de privacidad SNMPv3' }).getByRole('button', { name: 'Deshacer' }).click();
  const saves = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/connectors/cisco-ios/block'));
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  expect((await saves).postDataJSON()).toEqual({ fields: { 'switch.host': '192.0.2.12' }, secrets: { SW_AUTH: 'key-new' } });
});

test('quitar un aparato configurado lo borra, con confirmación', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors/add?connector=ipp');
  await page.getByRole('button', { name: 'Quitar este aparato' }).click();
  const deletes = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().endsWith('/connectors/ipp/block'));
  await page.getByRole('dialog').getByRole('button', { name: 'Quitar' }).click();
  await deletes;
  await expect(page).toHaveURL(/\/settings\/sources$/);
  await expect(page.locator('.devices li', { hasText: 'ipp' })).toHaveCount(0);
});

test('el lector no agrega ni configura', async ({ page, home }) => {
  await login(page, home, 'viewer');
  await go(page, home, '/devices/connectors');
  await expect(page.getByRole('link', { name: 'Agregar aparato' })).toHaveCount(0);
  await go(page, home, '/devices/connectors/add');
  await expect(page.getByText('Solo quien administra agrega o configura aparatos.')).toBeVisible();
  await go(page, home, '/settings/sources');
  await expect(page.locator('.devices')).toHaveCount(0);
});

test('en inglés, cada campo con su etiqueta traducida, y lo que se manda usa el nombre de siempre', async ({ page, home }) => {
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/devices/connectors/add?connector=ipp');
  await page.getByLabel('Printer IP (optional)').fill('192.0.2.76');
  const asks = page.waitForRequest((r) => r.url().endsWith('/connectors/ipp/test'));
  await page.getByRole('button', { name: 'Test connection' }).click();
  expect((await asks).postDataJSON().fields).toMatchObject({ 'printer.ip': '192.0.2.76' });
});

test('otro destino: al cambiar adónde se conecta, las contraseñas guardadas no viajan y hay que escribirlas de nuevo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors/add?connector=cisco-ios');
  const ip = page.getByLabel(/^IP del switch/), test = page.getByRole('button', { name: 'Probar conexión' });
  await expect(page.locator('.secret', { hasText: 'Usuario SNMPv3 de lectura' })).toContainText('Puesto');
  await ip.fill('192.0.2.13');
  await expect(page.getByText('Cambió adónde se conecta: escribe de nuevo sus contraseñas para este destino.')).toBeVisible();
  await expect(page.locator('.secret', { hasText: 'Usuario SNMPv3 de lectura' })).not.toContainText('Puesto');
  await expect(test).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Guardar', exact: true })).toBeDisabled();
  await page.getByLabel(/Usuario SNMPv3 de lectura/).fill('viewer');
  await page.getByLabel(/Clave de autenticación SNMPv3/).fill('key-a');
  await page.getByLabel(/Clave de privacidad SNMPv3/).fill('p-key');
  const asks = page.waitForRequest((r) => r.url().endsWith('/connectors/cisco-ios/test'));
  await test.click();
  expect((await asks).postDataJSON()).toEqual({ fields: { 'switch.host': '192.0.2.13' }, secrets: { SW_USER: 'viewer', SW_AUTH: 'key-a', SW_PRIV: 'p-key' } });
  await expect(page.getByText(/Leyó bien, en/)).toBeVisible();
  // De regreso al destino guardado, las guardadas valen otra vez.
  await ip.fill('192.0.2.12');
  await expect(page.getByText(/Cambió adónde se conecta/)).toHaveCount(0);
});

test('otro destino sin secretos: el servidor lo rechaza y se dice', async ({ page, home }) => {
  await login(page, home);
  const r = await page.evaluate(async () => { const x = await fetch('/api/v1/connectors/cisco-ios/test', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ fields: { 'switch.host': '192.0.2.13' } }) }); return [x.status, (await x.json()).code]; });
  expect(r).toEqual([400, 'other_destination']);
});

test('fuentes: la nota de una fuente sana se ve (sondas midiendo la puerta de enlace), en es y en', async ({ page, home }) => {
  await home.sim({ noInventory: true });
  await login(page, home);
  await go(page, home, '/settings/sources');
  await expect(page.locator('tbody tr', { hasText: 'Vigilancia' })).toContainText('El inventario no tiene equipos que vigilar: se mide la puerta de enlace (192.0.2.1)');
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/settings/sources');
  await expect(page.locator('tbody tr', { hasText: 'Monitoring' })).toContainText('measuring the default gateway (192.0.2.1)');
});
