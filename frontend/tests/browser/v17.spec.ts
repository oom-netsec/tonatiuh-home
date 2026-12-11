// Contract 1.17: the Wi-Fi detail (the 9800's «Client Details») and the TP-Link. Each test failed before its change.
import AxeBuilder from '@axe-core/playwright';
import { login, expect, go, test } from './base';

const TABLET = '00:00:5e:00:53:18';

test('Wi-Fi: al tocar un cliente se abre su ficha: estado, calidad con la peor, historia y gráficas de RSSI y SNR', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' });
  for (const t of ['RedEjemplo', 'AP Centro', '802.11', 'WPA2-PSK', '192.0.2.']) await expect(f).toContainText(t);
  await expect(f.getByText(/dBm/).first()).toBeVisible();
  await expect(f.locator('dt', { hasText: 'VLAN' }).locator('+ dd')).toHaveText('10');
  await expect(f.getByRole('status')).toHaveText('Ficha Wi-Fi de iPad: lista.'); // the screen reader hears it finished loading
  const level = await page.evaluate(async (m) => (await (await fetch(`/api/v1/network/wifi/clients/${m}`)).json()).now.quality.level, TABLET);
  await expect(f.getByRole('region', { name: 'Calidad' })).toContainText(`${{ good: 'Buena', regular: 'Regular', bad: 'Mala' }[level as string]}. Por la señal (RSSI)`);
  const h = f.getByRole('region', { name: 'Historia' });
  // in the order it happened, with day and time
  const DAY = '\\d{1,2} \\p{L}+\\.?, \\d{2}:\\d{2}';
  await expect(h.getByRole('listitem')).toHaveText([new RegExp(`^Sin datos de ${DAY} a ${DAY}`, 'u'), new RegExp(`^Desconectado de ${DAY} a ${DAY}`, 'u'), new RegExp(`^${DAY}: pasó de AP (Sur|Norte) a AP Centro`, 'u')]);
  await expect(h.getByRole('img', { name: /RSSI/ })).toBeVisible();
  await expect(h.getByRole('img', { name: /SNR/ })).toBeVisible();
  await expect(f.getByRole('link', { name: 'Historia completa de la MAC' })).toHaveAttribute('href', `/network/record/${TABLET}`);
});

test('TP-Link: en la lista va «vía TP-Link» y su ficha dice banda, tráfico y que no da la señal', async ({ page, home }) => {
  await home.sim({ silence: true, tplink: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const row = page.locator('tr', { hasText: 'Portátil invitada' });
  await expect(row).toContainText('vía TP-Link');
  await expect(row).toContainText('El TP-Link no da la señal');
  await row.getByRole('button', { name: 'Ficha Wi-Fi de Portátil invitada' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de Portátil invitada' });
  await expect(f).toContainText('vía TP-Link');
  await expect(f).toContainText('5 GHz');
  await expect(f).toContainText('Invitados');
  await expect(f).toContainText(/2\.4 Mb\/s/);
  await expect(f).toContainText('El TP-Link no da la señal');
  await expect(f.getByRole('region', { name: 'Calidad' })).toHaveCount(0);
});

test('Equipos y mapa: la ficha se abre desde el equipo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  await page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' }).getByRole('button', { name: 'Cerrar' }).first().click();
  await go(page, home, '/');
  await page.getByRole('button', { name: /^iPad, / }).first().click(); // its mark on the map
  await page.getByRole('button', { name: 'Ficha Wi-Fi' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
});

test('lo mínimo (como lo ve la pared): sin IP, VLAN, autenticación ni historia, la ficha no inventa nada', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route((u) => decodeURIComponent(u.pathname) === `/api/v1/network/wifi/clients/${TABLET}`, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, now: { ...x.now, ip: null, vlan: null, authentication: null }, history: null } }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' });
  await expect(f).toContainText('AP Centro');
  await expect(f.locator('dt', { hasText: 'VLAN' })).toHaveCount(0);
  await expect(f.locator('dt', { hasText: 'Autenticación' })).toHaveCount(0);
  await expect(f.getByRole('region', { name: 'Historia' })).toHaveCount(0);
  await expect(f).not.toContainText(/null|undefined/);
});

test('Ajustes → Fuentes: el TP-Link, ocupado (aviso) o bloqueado (caído), con su motivo', async ({ page, home }) => {
  await home.sim({ silence: true, tplinkSource: 'busy' });
  await login(page, home);
  await go(page, home, '/settings/sources');
  const row = page.locator('tr', { hasText: 'TP-Link' });
  await expect(row).toContainText('Hay otra sesión de administrador abierta en el TP-Link');
  await home.sim({ tplinkSource: 'blocked' });
  await go(page, home, '/settings/sources');
  await expect(row).toContainText('bloqueó la entrada por demasiados intentos');
  await home.sim({ tplinkSource: 'password' });
  await go(page, home, '/settings/sources');
  await expect(row).toContainText('no aceptó el usuario o la contraseña');
  await expect(row).toContainText('15 min');
  await home.sim({ tplinkSource: 'ownSession' });
  await go(page, home, '/settings/sources');
  await expect(row).toContainText('La sesión anterior de Tonatiuh en el TP-Link no se cerró');
});

for (const language of ['es', 'en']) test(`${language}: la ficha cabe en 360 px y pasa AA`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await login(page, home, 'admin', { language });
  await go(page, home, '/network/wifi');
  await page.getByRole('button', { name: language === 'es' ? 'Ficha Wi-Fi de iPad' : 'Wi-Fi details for iPad' }).click();
  await page.getByRole('dialog').waitFor();
  await page.waitForTimeout(400);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).include('dialog[open]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});

test('mapa y Equipos abren la misma MAC: la que tiene Wi-Fi, aunque no sea la primera', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/devices?*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, data: x.data.map((e: any) => (e.name === 'iPad' ? { ...e, interfaces: [{ ...e.interfaces[0], id: '0197a000-0000-7000-8000-0000000fa001', mac: '00:00:5e:00:53:f1', where: null }, ...e.interfaces] } : e)) } }); });
  const requested: string[] = [];
  page.on('request', (r) => { const u = decodeURIComponent(r.url()); if (u.includes('/network/wifi/clients/')) requested.push(u.split('/clients/')[1]!.split('?')[0]!); });
  await login(page, home);
  await go(page, home, '/devices');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  await page.keyboard.press('Escape');
  await go(page, home, '/');
  await page.getByRole('button', { name: /^iPad, / }).first().click();
  await page.getByRole('button', { name: 'Ficha Wi-Fi' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  expect(requested).toEqual([TABLET, TABLET]);
});

test('TP-Link: lo que falta lo dice la nota del núcleo (en su idioma), no un texto fijo; una MAC que nunca se vio da 404 con su mensaje', async ({ page, home }) => {
  await home.sim({ silence: true, tplink: true });
  await page.route((u) => decodeURIComponent(u.pathname) === '/api/v1/network/wifi/clients/00:00:5e:00:53:a1', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, tplink: { ...x.tplink, note: 'Nota de prueba del núcleo', texts: {} } } }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await page.locator('tr', { hasText: 'Portátil invitada' }).getByRole('button', { name: 'Ficha Wi-Fi de Portátil invitada' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de Portátil invitada' })).toContainText('Nota de prueba del núcleo');
  await page.keyboard.press('Escape');
  const r = await page.evaluate(async () => { const x = await fetch('/api/v1/network/wifi/clients/00:00:5e:00:53:ee'); return [x.status, (await x.json()).message]; });
  expect(r).toEqual([404, 'No se ha visto esa MAC']); // error.wifi.not_seen: the dialog shows the Failure's message
});

test('Wi-Fi sin datos del controlador: arriba lo dice, y los clientes del TP-Link se ven', async ({ page, home }) => {
  await home.sim({ silence: true, tplink: true, ewcNoData: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(page.getByRole('alert').filter({ hasText: 'El controlador no ha dado datos' })).toBeVisible();
  await expect(page.locator('tr', { hasText: 'Portátil invitada' })).toBeVisible();
  await expect(page.locator('tr', { hasText: 'iPad' })).toHaveCount(0);
  await home.sim({ ewcNoData: false });
  await go(page, home, '/network/wifi');
  await expect(page.locator('tr', { hasText: 'iPad' }).first()).toBeVisible();
  await expect(page.getByText('El controlador no ha dado datos')).toHaveCount(0);
});
