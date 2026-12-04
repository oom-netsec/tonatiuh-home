// Contrato 1.17: la ficha Wi-Fi («Client Details» del 9800) y el TP-Link del estudio. Cada prueba falló antes de su cambio.
import AxeBuilder from '@axe-core/playwright';
import { entrar, expect, ir, test } from './base';

const IPAD = '00:00:5e:00:53:18';

test('Wi-Fi: al tocar un cliente se abre su ficha: estado, calidad con la peor, historia y gráficas de RSSI y SNR', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' });
  for (const t of ['RedEjemplo', 'AP Centro', '802.11', 'WPA2-PSK', '192.0.2.']) await expect(f).toContainText(t);
  await expect(f.getByText(/dBm/).first()).toBeVisible();
  await expect(f.locator('dt', { hasText: 'VLAN' }).locator('+ dd')).toHaveText('10');
  await expect(f.getByRole('status')).toHaveText('Ficha Wi-Fi de iPad: lista.'); // el lector oye que terminó de cargar
  const nivel = await page.evaluate(async (m) => (await (await fetch(`/api/v1/red/wifi/clientes/${m}`)).json()).ahora.calidad.nivel, IPAD);
  await expect(f.getByRole('region', { name: 'Calidad' })).toContainText(`${{ buena: 'Buena', regular: 'Regular', mala: 'Mala' }[nivel as string]}. Por la señal (RSSI)`);
  const h = f.getByRole('region', { name: 'Historia' });
  // en el orden en que pasó, con día y hora
  const DIA = '\\d{1,2} \\p{L}+\\.?, \\d{2}:\\d{2}';
  await expect(h.getByRole('listitem')).toHaveText([new RegExp(`^Sin datos de ${DIA} a ${DIA}`, 'u'), new RegExp(`^Desconectado de ${DIA} a ${DIA}`, 'u'), new RegExp(`^${DIA}: pasó de AP (Sur|Norte) a AP Centro`, 'u')]);
  await expect(h.getByRole('img', { name: /RSSI/ })).toBeVisible();
  await expect(h.getByRole('img', { name: /SNR/ })).toBeVisible();
  await expect(f.getByRole('link', { name: 'Historia completa de la MAC' })).toHaveAttribute('href', `/red/expediente/${IPAD}`);
});

test('TP-Link del estudio: en la lista va «vía TP-Link estudio» y su ficha dice banda, tráfico y que no da la señal', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const fila = page.locator('tr', { hasText: 'Portátil invitada' });
  await expect(fila).toContainText('vía TP-Link estudio');
  await expect(fila).toContainText('El TP-Link no da la señal');
  await fila.getByRole('button', { name: 'Ficha Wi-Fi de Portátil invitada' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de Portátil invitada' });
  await expect(f).toContainText('vía TP-Link estudio');
  await expect(f).toContainText('5 GHz');
  await expect(f).toContainText('Invitados');
  await expect(f).toContainText(/2\.4 Mb\/s/);
  await expect(f).toContainText('El TP-Link no da la señal');
  await expect(f.getByRole('region', { name: 'Calidad' })).toHaveCount(0);
});

test('Equipos y mapa: la ficha se abre desde el equipo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  await page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' }).getByRole('button', { name: 'Cerrar' }).first().click();
  await ir(page, casa, '/');
  await page.getByRole('button', { name: /^iPad, / }).first().click(); // su marca en el mapa
  await page.getByRole('button', { name: 'Ficha Wi-Fi' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
});

test('lo mínimo (como lo ve la pared): sin IP, VLAN, autenticación ni historia, la ficha no inventa nada', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route((u) => decodeURIComponent(u.pathname) === `/api/v1/red/wifi/clientes/${IPAD}`, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, ahora: { ...x.ahora, ip: null, vlan: null, autenticacion: null }, historia: null } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' });
  await expect(f).toContainText('AP Centro');
  await expect(f.locator('dt', { hasText: 'VLAN' })).toHaveCount(0);
  await expect(f.locator('dt', { hasText: 'Autenticación' })).toHaveCount(0);
  await expect(f.getByRole('region', { name: 'Historia' })).toHaveCount(0);
  await expect(f).not.toContainText(/null|undefined/);
});

test('Ajustes → Fuentes: el TP-Link del estudio, ocupado (aviso) o bloqueado (caído), con su motivo', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplinkFuente: 'ocupado' });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/fuentes');
  const fila = page.locator('tr', { hasText: 'TP-Link del estudio' });
  await expect(fila).toContainText('Hay otra sesión de administrador abierta en el TP-Link');
  await casa.sim({ tplinkFuente: 'bloqueado' });
  await ir(page, casa, '/ajustes/fuentes');
  await expect(fila).toContainText('bloqueó la entrada por demasiados intentos');
  await casa.sim({ tplinkFuente: 'contrasena' });
  await ir(page, casa, '/ajustes/fuentes');
  await expect(fila).toContainText('no aceptó el usuario o la contraseña');
  await expect(fila).toContainText('15 min');
  await casa.sim({ tplinkFuente: 'sesionPropia' });
  await ir(page, casa, '/ajustes/fuentes');
  await expect(fila).toContainText('La sesión anterior de Tonatiuh en el TP-Link no se cerró');
});

for (const idioma of ['es', 'en']) test(`${idioma}: la ficha cabe en 360 px y pasa AA`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: idioma === 'es' ? 'Ficha Wi-Fi de iPad' : 'Wi-Fi details for iPad' }).click();
  await page.getByRole('dialog').waitFor();
  await page.waitForTimeout(400);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).include('dialog[open]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});

test('mapa y Equipos abren la misma MAC: la que tiene Wi-Fi, aunque no sea la primera', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/equipos?*', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, datos: x.datos.map((e: any) => (e.nombre === 'iPad' ? { ...e, interfaces: [{ ...e.interfaces[0], id: '0197a000-0000-7000-8000-0000000fa001', mac: '00:00:5e:00:53:f1', donde: null }, ...e.interfaces] } : e)) } }); });
  const pedidas: string[] = [];
  page.on('request', (r) => { const u = decodeURIComponent(r.url()); if (u.includes('/red/wifi/clientes/')) pedidas.push(u.split('/clientes/')[1]!.split('?')[0]!); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de iPad' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  await page.keyboard.press('Escape');
  await ir(page, casa, '/');
  await page.getByRole('button', { name: /^iPad, / }).first().click();
  await page.getByRole('button', { name: 'Ficha Wi-Fi' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de iPad' })).toContainText('AP Centro');
  expect(pedidas).toEqual([IPAD, IPAD]);
});

test('TP-Link: lo que falta lo dice la nota del núcleo (en su idioma), no un texto fijo; una MAC que nunca se vio da 404 con su mensaje', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await page.route((u) => decodeURIComponent(u.pathname) === '/api/v1/red/wifi/clientes/00:00:5e:00:53:a1', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, tplink: { ...x.tplink, nota: 'Nota de prueba del núcleo', textos: {} } } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await page.locator('tr', { hasText: 'Portátil invitada' }).getByRole('button', { name: 'Ficha Wi-Fi de Portátil invitada' }).click();
  await expect(page.getByRole('dialog', { name: 'Ficha Wi-Fi de Portátil invitada' })).toContainText('Nota de prueba del núcleo');
  await page.keyboard.press('Escape');
  const r = await page.evaluate(async () => { const x = await fetch('/api/v1/red/wifi/clientes/00:00:5e:00:53:ee'); return [x.status, (await x.json()).mensaje]; });
  expect(r).toEqual([404, 'No se ha visto esa MAC']); // error.wifi.no_visto: el diálogo enseña el mensaje de la Falla
});

test('Wi-Fi sin datos del controlador: arriba lo dice, y los clientes del TP-Link se ven', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true, ewcSinDatos: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(page.getByRole('alert').filter({ hasText: 'El controlador no ha dado datos' })).toBeVisible();
  await expect(page.locator('tr', { hasText: 'Portátil invitada' })).toBeVisible();
  await expect(page.locator('tr', { hasText: 'iPad' })).toHaveCount(0);
  await casa.sim({ ewcSinDatos: false });
  await ir(page, casa, '/red/wifi');
  await expect(page.locator('tr', { hasText: 'iPad' }).first()).toBeVisible();
  await expect(page.getByText('El controlador no ha dado datos')).toHaveCount(0);
});
