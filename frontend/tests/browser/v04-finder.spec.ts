// 0.4: «Add device» is a brand and model finder over the supported-device catalog, then the connector form with «Test connection».
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const ADD = '/devices/connectors/add';
const search = (page: Page) => page.getByRole('searchbox', { name: 'Busca la marca o el modelo' });

test('buscar, elegir y ver qué verás, qué no, el nivel, los pasos y la guía; luego el formulario de siempre', async ({ page, home, complaints }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors');
  await page.getByRole('link', { name: 'Agregar aparato' }).click();
  await search(page).fill('9800');
  await expect(page.locator('.finder').getByRole('status')).toHaveText('1 resultado');
  await page.getByRole('button', { name: /Cisco · Controlador inalámbrico integrado Catalyst 9800/ }).click();
  const entry = page.getByRole('region', { name: /Cisco · Controlador inalámbrico integrado Catalyst 9800/ });
  await expect(entry.getByRole('heading', { level: 2 })).toBeFocused();
  await expect(entry.getByRole('list', { name: 'Lo que verás' })).toContainText('Clientes Wi-Fi: en qué AP, en qué banda y su señal');
  await expect(entry.getByRole('list', { name: 'Lo que no' })).toContainText('Lo que entra por cable o por otro router');
  await expect(entry.locator('.level')).toHaveText('Sin verificar todavía'); // never more than was tested
  await expect(entry.getByRole('list', { name: 'Pasos en tu equipo' }).getByRole('listitem')).toHaveCount(4);
  await expect(entry.getByRole('link')).toHaveCount(0); // no guide link until the core gives the docs base; never an address of the app's own
  await entry.getByRole('button', { name: 'Configurar la conexión' }).click();
  await expect(page.getByLabel(/URL de RESTCONF/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Probar conexión' })).toBeDisabled();
  // Back to the entry, and from there to the finder with what was typed.
  await page.getByRole('button', { name: 'Atrás' }).click();
  await expect(entry).toBeVisible();
  await entry.getByRole('button', { name: 'Atrás' }).click();
  await expect(search(page)).toHaveValue('9800');
  expect(complaints).toEqual([]);
});

test('un modelo completo encuentra su entrada por el patrón; solo por descubrimiento se dice claro', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('GS308E');
  await page.getByRole('button', { name: /Netgear · Switches Plus/ }).click();
  const entry = page.getByRole('region', { name: /Netgear · Switches Plus/ });
  await expect(entry).toContainText('Solo por descubrimiento');
  await expect(entry).toContainText('igual aparece en tu red');
  await expect(entry.getByRole('list', { name: 'Lo que no' })).toContainText('los switches Plus no tienen SNMP');
  await expect(entry.getByRole('button', { name: 'Configurar la conexión' })).toHaveCount(0);
});

test('un conector que todavía no está disponible se enseña, pero no se configura', async ({ page, home }) => {
  // Every phase-B connector is built now (upcoming: []); the core would say available: false for one that is not.
  await page.route('**/api/v1/connectors/devices', async (r) => { const l = await (await r.fetch()).json(); return r.fulfill({ json: l.map((e: { id: string }) => (e.id === 'tplink_omada' ? { ...e, available: false } : e)) }); });
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('OC200');
  await expect(page.getByRole('button', { name: /TP-Link · Controlador Omada/ })).toContainText('Todavía no disponible');
  await page.getByRole('button', { name: /TP-Link · Controlador Omada/ }).click();
  const entry = page.getByRole('region', { name: /TP-Link · Controlador Omada/ });
  await expect(entry).toContainText('Esta conexión no está disponible en esta versión');
  await expect(entry.getByRole('button', { name: 'Configurar la conexión' })).toHaveCount(0);
});

test('mi equipo no está: se dice que igual aparece por descubrimiento; y si nada coincide, se dice', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('zzz-9');
  await expect(page.locator('.finder').getByRole('status')).toHaveText('Nada con «zzz-9».');
  const none = page.getByRole('region', { name: 'Mi equipo no está' });
  await expect(none).toContainText('por descubrimiento');
});

test('con teclado: escribir, bajar a un resultado y entrar; los cuatro niveles se dicen', async ({ page, home }) => {
  const LEVELS = [['hardware', 'Verificado en el equipo'], ['vendor_software', 'Verificado en el software del fabricante'], ['recorded', 'Probado con respuestas grabadas'], ['community', 'Reportado por la comunidad']] as const;
  await page.route('**/api/v1/connectors/devices', async (r) => { const l = await (await r.fetch()).json(); return r.fulfill({ json: l.map((e: object, i: number) => (i < 4 ? { ...e, verified: { level: LEVELS[i]![0], testedOn: 'a lab', tonatiuh: '0.4' } } : e)) }); });
  await login(page, home);
  await go(page, home, ADD);
  await search(page).focus();
  await page.keyboard.type('cisco');
  await page.keyboard.press('Tab');
  await expect(page.locator('.results button').first()).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('.level')).toHaveText(LEVELS[0][1]);
  await expect(page.locator('.entry')).toContainText('Probado: a lab, con Tonatiuh 0.4'); // what was tested, always next to the level (audit 0.4 K4)
  for (const [i, [, level]] of LEVELS.entries()) {
    await page.getByRole('button', { name: 'Atrás' }).click();
    await search(page).fill('');
    await page.locator('.results button').nth(i).click();
    await expect(page.locator('.level')).toHaveText(level);
  }
});

test('en inglés, y en un teléfono sin moverse de lado', async ({ page, home }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, ADD);
  await page.getByRole('searchbox', { name: 'Search for the brand or model' }).fill('archer');
  await page.getByRole('button', { name: /TP-Link · Archer/ }).click();
  const entry = page.getByRole('region', { name: /TP-Link · Archer/ });
  await expect(entry.getByRole('list', { name: "What you'll see" })).toContainText('Connected clients, by band, with their name and address');
  await expect(entry.locator('.level')).toHaveText('Not verified yet');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await go(page, home, ADD);
  await page.getByRole('searchbox', { name: 'Search for the brand or model' }).fill('printer');
  await page.getByRole('button', { name: /Any brand · Network printers/ }).click();
  await expect(page.locator('.level')).toHaveText('Verified on hardware');
});

test('con las direcciones del núcleo (un release): guía de la versión que corre y formulario de reporte, en otra pestaña', async ({ page, home }) => {
  await home.sim({ release: true });
  await login(page, home);
  await go(page, home, ADD);
  const none = page.getByRole('region', { name: 'Mi equipo no está' });
  await expect(none.getByRole('link', { name: /Guía general/ })).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/es/devices/other.md#anything-else');
  const report = none.getByRole('link', { name: /Reportar mi equipo/ });
  await expect(report).toHaveAttribute('href', 'https://example.invalid/tonatiuh/issues/new?template=device_report.yml');
  await expect(report).toHaveAttribute('target', '_blank');
  await expect(report).toHaveAttribute('rel', 'noopener noreferrer');
  await search(page).fill('9800');
  await page.getByRole('button', { name: /Cisco · Controlador inalámbrico integrado Catalyst 9800/ }).click();
  await expect(page.getByRole('link', { name: /Guía: Cisco/ })).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/es/devices/cisco.md#ewc');
  // In English, the English guide.
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, ADD);
  await expect(page.getByRole('region', { name: "My device isn't listed" }).getByRole('link', { name: /generic guide/i })).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/devices/other.md#anything-else');
});

test('una dirección de documentos mala no rompe la pantalla: sin esos enlaces', async ({ page, home, complaints }) => {
  await home.sim({ release: true });
  await page.route('**/api/v1/settings/about', async (r) => { const a = await (await r.fetch()).json(); return r.fulfill({ json: { ...a, docsBase: 'not an address', deviceReportUrl: 'javascript:alert(1)' } }); });
  await login(page, home);
  await go(page, home, ADD);
  const none = page.getByRole('region', { name: 'Mi equipo no está' });
  await expect(none).toBeVisible();
  await expect(none.getByRole('link')).toHaveCount(0);
  await search(page).fill('9800');
  await page.getByRole('button', { name: /Cisco · Controlador inalámbrico/ }).click();
  await expect(page.locator('.entry').getByRole('link')).toHaveCount(0);
  expect(complaints).toEqual([]);
});

test('si el catálogo no llega se dice, con «Reintentar», y «Mi equipo no está» sigue ahí', async ({ page, home }) => {
  let fail = true;
  await page.route('**/api/v1/connectors/devices', (r) => (fail ? r.fulfill({ status: 503, json: { code: 'unavailable', message: 'El núcleo no contesta' } }) : r.fallback()));
  await login(page, home);
  await go(page, home, ADD);
  await expect(page.getByRole('alert')).toContainText('No se pudo cargar la lista de equipos');
  await expect(page.getByRole('region', { name: 'Mi equipo no está' })).toBeVisible();
  fail = false;
  await page.getByRole('button', { name: 'Reintentar' }).click();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await search(page).fill('9800');
  await expect(page.locator('.finder').getByRole('status')).toHaveText('1 resultado');
});

test('lo que no tiene nada que configurar aquí lleva adonde sí: una cámara a «Agregar equipo», con su marca; syslog a sus equipos', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('hikvision');
  await page.getByRole('button', { name: /Hikvision/ }).click();
  await expect(page.locator('.entry')).toContainText('Las cámaras se agregan una por una');
  await page.getByRole('link', { name: 'Agregar la cámara' }).click();
  await expect(page).toHaveURL(/\/devices\/new\?video=onvif&model=Hikvision$/);
  await page.getByRole('button', { name: 'Quién es' }).click();
  await expect(page.getByLabel('Modelo')).toHaveValue('Hikvision');
  await expect(page.getByRole('combobox', { name: /^Tipo/ })).toHaveValue('camera');
  await go(page, home, ADD);
  await search(page).fill('syslog');
  await page.locator('.results button').first().click();
  await expect(page.locator('.entry')).toContainText('Aquí no hay nada que configurar');
  await expect(page.getByRole('link', { name: 'Ir a su equipo' })).toHaveAttribute('href', '/devices');
});

test('lo que no tiene letras ni números no es una búsqueda', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('!!!');
  await expect(page.locator('.finder').getByRole('status')).toHaveText('');
});

test('la familia se dice en el idioma de la pantalla y se busca en él; «cualquier marca» no es una marca que buscar', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, ADD);
  await search(page).fill('impresoras');
  await page.getByRole('button', { name: /Cualquier marca · Impresoras de red \(IPP\)/ }).click();
  await expect(page.getByRole('region', { name: 'Cualquier marca · Impresoras de red (IPP)' })).toBeVisible();
  await page.getByRole('button', { name: 'Atrás' }).click();
  await search(page).fill('marca');
  await expect(page.locator('.finder').getByRole('status')).toHaveText('Nada con «marca».');
});
