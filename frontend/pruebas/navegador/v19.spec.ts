// Contrato 1.19: los clientes del TP-Link como los del controlador, pero no se bloquean desde Tonatiuh (`bloqueable`). Cada prueba falló antes de su cambio.
import { entrar, expect, ir, test, uid } from './base';

const TP = '00:00:5e:00:53:a1';

test('Wi-Fi: «Bloquear» solo en los que se pueden bloquear; los del TP-Link traen velocidad, SSID y desde cuándo', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const tp = page.locator('tr', { hasText: 'Portátil invitada' });
  await expect(tp.getByRole('button', { name: /^Bloquear/ })).toHaveCount(0);
  await expect(tp).toContainText('Mb/s');
  await expect(tp).toContainText('RedEstudio');
  await expect(page.locator('tr', { hasText: 'iPad' }).getByRole('button', { name: /^Bloquear/ })).toHaveCount(1);
});

test('la MAC del TP-Link: sin «Bloquear en el Wi-Fi…» y su registro de 7 días cuenta el TP-Link, sin «Sin Wi-Fi»', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await entrar(page, casa);
  await ir(page, casa, `/red/expediente/${TP}`);
  await expect(page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' })).toHaveCount(0);
  const punto = page.locator('.dosp > div', { hasText: 'Punto' });
  await expect(punto).toContainText('TP-Link estudio');
  await expect(punto).not.toContainText('Sin Wi-Fi');
});

test('la página del equipo: sin «Bloquear en el Wi-Fi…» bajo la MAC que va vía TP-Link; con ella, si la ve el controlador', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let tplink = true;
  await page.route('**/api/v1/red/wifi/clientes', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: x.map((c: any) => (c.nombre === 'iPad' && tplink ? { ...c, via: 'tplink', ap: 'TP-Link estudio', bloqueable: false } : c)) }); });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(24)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'iPad' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' })).toHaveCount(0);
  tplink = false;
  await ir(page, casa, `/equipos/${uid(24)}`);
  await expect(page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' })).toHaveCount(1);
});

test('ficha de uno del TP-Link: el estado viene lleno (red, velocidad, desde cuándo) y sin «Calidad» vacía', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: 'Ficha Wi-Fi de Portátil invitada' }).click();
  const f = page.getByRole('dialog', { name: 'Ficha Wi-Fi de Portátil invitada' });
  await expect(f.locator('dt', { hasText: 'Red' }).locator('+ dd')).toHaveText('RedEstudio');
  await expect(f.locator('dt', { hasText: 'Velocidad' }).locator('+ dd')).toContainText('Mb/s');
  await expect(f.getByRole('region', { name: 'Calidad' })).toHaveCount(0);
});

test('velocidad con decimales: 0.5 Mb/s se dice así, y desde 10 sin decimales', async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplink: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(page.locator('tr', { hasText: 'Impresora del estudio' })).toContainText('0.5 Mb/s');
  await expect(page.locator('tr', { hasText: 'Portátil invitada' })).toContainText('574 Mb/s');
});

test('bloquear una MAC que el controlador ya no ve (409 solo_cisco): lo dice y no deja reintentar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const TEL = '00:00:5e:00:53:16';
  await page.route('**/api/v1/red/wifi/bloqueos', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 409, json: { codigo: 'mac', mensaje: 'Solo se puede bloquear lo que ve el controlador Cisco; ese aparato está en el TP-Link del estudio', idPeticion: '-', textos: { mensaje: { clave: 'error.bloqueo.solo_cisco', datos: {} } } } }) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, `/red/expediente/${TEL}`);
  await page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' }).click();
  const d = page.getByRole('dialog');
  await d.getByRole('checkbox', { name: /Lo leí/ }).check();
  await d.getByLabel('Motivo').fill('Se perdió');
  await d.getByLabel(/Escribe «/).fill('teléfono a');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Bloquear', exact: true }).click();
  await expect(d.getByRole('alert')).toContainText('Solo se puede bloquear lo que ve el controlador Cisco');
  await d.getByLabel('PIN').fill('1234');
  await expect(d.getByRole('button', { name: 'Bloquear', exact: true })).toBeDisabled();
});
