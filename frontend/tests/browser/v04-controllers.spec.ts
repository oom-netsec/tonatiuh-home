// 0.4: Routers and controllers. What each router or controller connector read last, as the catalog promises; «sin dato», never a zero.
import AxeBuilder from '@axe-core/playwright';
import { login, expect, go, test } from './base';

const PAGE = '/network/controllers';

test('cada conector con su sistema, interfaces, WAN, APs, switches con PoE, gateways, sus avisos y «sin dato»', async ({ page, home, complaints }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network');
  await page.getByRole('navigation', { name: 'Vistas' }).getByRole('link', { name: 'Routers' }).click();
  await expect(page).toHaveURL(new RegExp(`${PAGE}$`));
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Routers y controladores');

  const wrt = page.getByRole('region', { name: /^OpenWrt/ });
  await expect(wrt.getByRole('heading', { level: 2 })).toHaveText('OpenWrt · main-router');
  await expect(wrt).toContainText('GL.iNet GL-MT6000');
  await expect(wrt).toContainText('3 en total: 1 por cable, 1 en Wi-Fi, 0 sin saber cómo, 1 solo por su préstamo de DHCP.');
  const lan2 = wrt.getByRole('table', { name: 'Interfaces' }).getByRole('row', { name: /lan2/ });
  await expect(lan2.getByRole('cell')).toHaveText(['lan2', 'abajo', 'sin dato', 'sin dato', 'sin dato', 'sin dato']); // not read: never 0
  await expect(wrt.getByRole('table', { name: 'Interfaces' }).getByRole('row', { name: /lan1/ }).getByRole('cell').last()).toHaveText('3');

  const unifi = page.getByRole('region', { name: /^UniFi/ });
  await expect(unifi.getByRole('table', { name: 'Puntos de acceso' }).getByRole('row', { name: /U6-Pro/ }).getByRole('cell').last()).toHaveText('sin dato');
  const sw = unifi.getByRole('table', { name: /Switch Office/ });
  await expect(sw.getByRole('row', { name: /^1 / }).getByRole('cell').last()).toHaveText('Encendido');
  await expect(sw.getByRole('row', { name: /^3 / }).getByRole('cell').last()).toHaveText('sin dato');
  await expect(unifi).toContainText('Quedaron fuera por no tener MAC: 1.');

  const omada = page.getByRole('region', { name: /^Omada/ });
  await expect(omada).toContainText('Gateway · ER605'); // D9
  await expect(omada).toContainText('Este controlador no da los puertos de este switch.');

  const fritz = page.getByRole('region', { name: /^FRITZ!Box/ });
  await expect(fritz).toContainText('No se pudo leer:');
  await expect(fritz).toContainText('Esta es la última lectura buena.');
  await expect(fritz).toContainText('Se lee por http sin cifrar: la contraseña y lo que lee viajan sin cifrar');
  await expect(page.getByRole('region', { name: /^Netgear/ })).toContainText('Todavía no se ha leído');

  await expect(page.locator('main')).toMatchAriaSnapshot({ name: 'controllers.aria.yml' });
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
  expect(complaints).toEqual([]);
});

test('quien no es admin ve el error público, sin direcciones ni rutas del recolector', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'viewer');
  await go(page, home, PAGE);
  const fritz = page.getByRole('region', { name: /^FRITZ!Box/ });
  await expect(fritz).toContainText('No se pudo leer: El equipo no contesta.'); // the core's public text, in the screen's language
  await expect(fritz).not.toContainText('192.0.2.1:49000');
});

test('en inglés y en un teléfono, sin moverse de lado; sin ninguno configurado, lo dice y lleva a agregarlo', async ({ page, home }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await home.sim({ silence: true });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, PAGE);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Routers and controllers');
  await expect(page.getByRole('region', { name: /^OpenWrt/ })).toContainText('3 in all: 1 by cable, 1 on Wi-Fi');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await home.sim({ noControllers: true });
  await go(page, home, PAGE);
  await expect(page.getByText('No router or controller is set up yet.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Add a router or controller' })).toHaveAttribute('href', '/devices/connectors/add');
});

test('desde «Agregar aparato», la entrada de un router lleva a lo que lee', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices/connectors/add');
  await page.getByRole('searchbox', { name: 'Busca la marca o el modelo' }).fill('openwrt');
  await page.locator('.results button').first().click();
  await page.getByRole('link', { name: 'Ver lo que lee' }).click();
  await expect(page).toHaveURL(/\/network\/controllers#c-openwrt$/);
  await expect(page.getByRole('region', { name: /^OpenWrt/ })).toBeVisible();
});

test('desde Salud, la fuente caída de un router lleva a lo que leyó', async ({ page, home }) => {
  await home.sim({ silence: true, routerSource: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.getByRole('link', { name: 'FRITZ!Box (TR-064)' }).click();
  await expect(page).toHaveURL(/\/network\/controllers#c-tr064$/);
  await expect(page.getByRole('region', { name: /^FRITZ!Box/ })).toContainText('No se pudo leer:');
});

test('puesto por http y sin ninguna lectura buena todavía: el aviso de texto claro ya sale (verificación 0.4 VK7)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, PAGE);
  await expect(page.getByRole('region', { name: /^Netgear/ })).not.toContainText('Se lee por http sin cifrar');
  const s = await page.evaluate(async () => (await fetch('/api/v1/connectors/netgear/block', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ fields: { 'netgear.url': 'http://192.0.2.1:5000' }, secrets: { NETGEAR_USER: 'lector', NETGEAR_PASSWORD: 'x' } }) })).status);
  expect(s).toBe(200);
  await go(page, home, PAGE);
  const ng = page.getByRole('region', { name: /^Netgear/ });
  await expect(ng).toContainText('Todavía no se ha leído');
  await expect(ng).toContainText('Se lee por http sin cifrar: la contraseña y lo que lee viajan sin cifrar');
});

test('«Probar conexión» de un router por http avisa que su contraseña viajó sin cifrar (verificación 0.4 VC4)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices/connectors/add');
  await page.getByRole('searchbox', { name: 'Busca la marca o el modelo' }).fill('openwrt');
  await page.locator('.results button').first().click();
  await page.getByRole('button', { name: 'Configurar la conexión' }).click();
  await page.getByLabel(/^Dirección del OpenWrt/).fill('http://192.0.2.1');
  await page.getByLabel(/^Usuario de solo lectura del OpenWrt/).fill('lector');
  await page.getByLabel(/^Contraseña de ese usuario/).fill('x');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.locator('.test')).toContainText('Se lee por http sin cifrar');
  await page.getByLabel(/^Dirección del OpenWrt/).fill('https://192.0.2.1');
  await page.getByRole('button', { name: 'Probar conexión' }).click();
  await expect(page.locator('.test')).toContainText('Leyó bien');
  await expect(page.locator('.test')).not.toContainText('Se lee por http sin cifrar');
});
