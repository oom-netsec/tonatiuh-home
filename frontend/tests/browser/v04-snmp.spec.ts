// Audit 0.4 K1: an SNMP switch is set up from «Add device», one by one, each with its own key, address, version and secrets.
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const sw = (page: Page, n: number) => page.getByRole('group', { name: `Switch ${n}` });

test('switches SNMP: uno v3 y uno v2c, cada uno con sus secretos; lo guardado vuelve como «Puesto»', async ({ page, home, complaints }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors/add');
  await page.getByRole('searchbox', { name: 'Busca la marca o el modelo' }).fill('jetstream');
  await page.locator('.results button').first().click();
  await page.getByRole('button', { name: 'Configurar la conexión' }).click();
  const one = sw(page, 1);
  await expect(one).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
  await one.getByLabel(/^Clave: minúsculas/).fill('switch'); // reserved
  await expect(one).toContainText('una distinta por switch');
  await one.getByLabel(/^Clave: minúsculas/).fill('core-2');
  await one.getByLabel('IP del switch').fill('192.0.2.5');
  await expect(one.getByLabel(/^Privacidad de v3/)).toHaveValue('aes');
  await one.getByLabel(/^Privacidad de v3/).selectOption('des');
  await one.getByLabel('Usuario SNMPv3 de solo lectura').fill('lector');
  await one.getByLabel('Clave de autenticación SNMPv3').fill('auth-de-ensayo');
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled(); // the privacy key is still missing
  await one.getByLabel('Clave de privacidad SNMPv3').fill('priv-de-ensayo');
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeEnabled();

  await page.getByRole('button', { name: 'Agregar un switch' }).click();
  const two = sw(page, 2);
  await two.getByLabel(/^Clave: minúsculas/).fill('old');
  await two.getByLabel('IP del switch').fill('192.0.2.6');
  await two.getByLabel(/^Versión de SNMP/).selectOption('v2c');
  await expect(two.getByLabel(/^Privacidad de v3/)).toHaveCount(0); // v3 only
  await expect(two.getByLabel('Usuario SNMPv3 de solo lectura')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
  await two.getByLabel(/^Comunidad v2c/).fill('comunidad-de-ensayo');

  const put = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/connectors/snmp/block'));
  await page.getByRole('button', { name: 'Guardar' }).click();
  const body = (await put).postDataJSON();
  expect(body.fields['snmp.devices']).toEqual([{ key: 'core-2', host: '192.0.2.5', privacy: 'des' }, { key: 'old', host: '192.0.2.6', version: 'v2c' }]);
  expect(Object.keys(body.secrets).sort()).toEqual(['SNMP_CORE_2_AUTH', 'SNMP_CORE_2_PRIV', 'SNMP_CORE_2_USER', 'SNMP_OLD_COMMUNITY']);
  await expect(page).toHaveURL(/\/settings\/sources/);

  // Back to it: what was saved, secrets as «Set», never their values; nothing to retype to save again.
  await go(page, home, '/devices/connectors/add?connector=snmp');
  await expect(sw(page, 1).getByLabel(/^Clave: minúsculas/)).toHaveValue('core-2');
  await expect(sw(page, 1).getByText('Puesto')).toHaveCount(3);
  await expect(sw(page, 2).getByText('Puesto')).toHaveCount(1);
  await expect(page.getByRole('button', { name: 'Guardar' })).toBeEnabled();
  // Per row (verification 0.4 VK8): removing one switch leaves the other's saved secrets alone; a new one asks only for its own.
  await sw(page, 2).getByRole('button', { name: 'Quitar este switch' }).click();
  await expect(sw(page, 2)).toHaveCount(0);
  await expect(sw(page, 1).getByText('Puesto')).toHaveCount(3);
  await page.getByRole('button', { name: 'Agregar un switch' }).click();
  await sw(page, 2).getByLabel(/^Clave: minúsculas/).fill('rack');
  await sw(page, 2).getByLabel('IP del switch').fill('192.0.2.8');
  await expect(sw(page, 1).getByText('Puesto')).toHaveCount(3);
  await expect(sw(page, 2).getByLabel('Usuario SNMPv3 de solo lectura')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Guardar' })).toBeDisabled(); // rack's secrets are missing
  // And a key that now points elsewhere asks for its own again.
  await sw(page, 1).getByLabel('IP del switch').fill('192.0.2.9');
  await expect(sw(page, 1).getByText('Puesto')).toHaveCount(0);
  await expect(sw(page, 1).getByLabel('Usuario SNMPv3 de solo lectura')).toBeVisible();
  await sw(page, 1).getByLabel('IP del switch').fill('192.0.2.5');
  await expect(sw(page, 1).getByText('Puesto')).toHaveCount(3);
  // Saving without the removed one: its secrets go (VK3), the kept one's stay.
  await sw(page, 2).getByRole('button', { name: 'Quitar este switch' }).click();
  const again = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/connectors/snmp/block'));
  await page.getByRole('button', { name: 'Guardar' }).click();
  expect((await again).postDataJSON().secrets).toEqual({});
  const saved = await page.evaluate(async () => (await (await fetch('/api/v1/connectors/blocks')).json()).find((b: { id: string }) => b.id === 'snmp').secrets);
  expect(saved).toEqual({ SNMP_CORE_2_USER: true, SNMP_CORE_2_AUTH: true, SNMP_CORE_2_PRIV: true });
  expect(complaints).toEqual([]);
});
