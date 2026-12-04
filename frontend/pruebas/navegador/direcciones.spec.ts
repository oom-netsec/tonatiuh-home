// Direcciones de .1 a .254, con lo libre para fija aparte de lo que reparte el módem (2026-11-30).
import { entrar, expect, ir, test } from './base';

test('dos zonas: dónde empieza el módem, los dos totales y un filtro para cada libre', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const d = await page.evaluate(async () => (await fetch('/api/v1/red/direcciones')).json()) as { dhcpDesde: string; direcciones: { ip: string; modo: string; mac: string | null }[] };
  const n = (ip: string) => Number(ip.split('.')[3]), corte = n(d.dhcpDesde), libres = d.direcciones.filter((x) => x.modo === 'libre' && !x.mac);
  const fija = libres.filter((x) => n(x.ip) < corte).length, modem = libres.length - fija;
  expect(d.direcciones).toHaveLength(254);
  await expect(page.getByText(`${fija} libres para fija y ${modem} libres del módem.`)).toBeVisible();
  await expect(page.getByRole('heading', { name: new RegExp(`^Para IP fija.*192\\.0\\.2\\.1 a \\.${corte - 1} · ${fija} libres`) })).toBeVisible();
  await expect(page.getByRole('heading', { name: new RegExp(`^Las reparte el módem.*192\\.0\\.2\\.${corte} a \\.254 · ${modem} libres`) })).toBeVisible();
  await expect(page.locator('.mapa span')).toHaveCount(254);
  await expect(page.locator('.zona.modem .mapa span').first()).toHaveText(String(corte));
  await expect(page.getByText(/libres de \d/)).toHaveCount(0);
  await page.getByRole('button', { name: 'Libres para fija' }).click();
  await expect(page.locator('tbody tr')).toHaveCount(fija);
  await expect(page.locator('tbody tr').first()).toContainText('libre para fija');
  await page.getByRole('button', { name: 'Libres del módem' }).click();
  await expect(page.locator('tbody tr')).toHaveCount(modem);
  await expect(page.locator('tbody tr').first()).toContainText('libre del módem');
});

test('si el módem empieza a media decena, cada número sigue en su columna; sin zona del módem no sale vacía', async ({ page, casa }) => {
  let corte = '192.0.2.64';
  await page.route('**/api/v1/red/direcciones', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), dhcpDesde: corte } }));
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const x = (n: number) => page.locator('.mapa span', { hasText: new RegExp(`^${n}$`) }).evaluate((e) => Math.round(e.getBoundingClientRect().left));
  expect(Math.abs((await x(64)) - (await x(4)))).toBeLessThanOrEqual(1);
  corte = '192.0.2.255';
  await ir(page, casa, '/red/direcciones');
  await expect(page.locator('.zona')).toHaveCount(1);
});

for (const [an, al, cols] of [[390, 844, 10], [834, 1194, 20], [1194, 834, 20], [1440, 900, 40]] as const) test(`la cuadrícula de 254 se lee a ${an} px`, async ({ page, casa }) => {
  await page.setViewportSize({ width: an, height: al });
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const r = await page.locator('.mapa span').evaluateAll((l) => ({
    cortados: l.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1).map((e) => e.textContent),
    letra: Math.min(...l.map((e) => parseFloat(getComputedStyle(e).fontSize))), ancho: Math.min(...l.map((e) => e.getBoundingClientRect().width)),
    cols: new Set(l.map((e) => Math.round(e.getBoundingClientRect().left))).size, fuera: document.documentElement.scrollWidth - innerWidth,
  }));
  expect(r.cortados).toEqual([]);
  expect(r.letra).toBeGreaterThanOrEqual(11);
  expect(r.ancho).toBeGreaterThanOrEqual(24);
  expect(r.cols).toBe(cols);
  expect(r.fuera).toBeLessThanOrEqual(0);
});
