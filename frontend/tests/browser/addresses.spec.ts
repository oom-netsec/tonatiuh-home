// Addresses from .1 to .254, with the free ones for static apart from what the modem hands out (2026-11-30).
import { login, expect, go, test } from './base';

test('dos zonas: dónde empieza el módem, los dos totales y un filtro para cada libre', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/addresses');
  const d = await page.evaluate(async () => (await fetch('/api/v1/network/addresses')).json()) as { dhcpStart: string; addresses: { ip: string; mode: string; mac: string | null }[] };
  const n = (ip: string) => Number(ip.split('.')[3]), cut = n(d.dhcpStart), free = d.addresses.filter((x) => x.mode === 'free' && !x.mac);
  const fixed = free.filter((x) => n(x.ip) < cut).length, modem = free.length - fixed;
  expect(d.addresses).toHaveLength(254);
  await expect(page.getByText(`${fixed} libres para fija y ${modem} libres del módem.`)).toBeVisible();
  await expect(page.getByRole('heading', { name: new RegExp(`^Para IP fija.*192\\.0\\.2\\.1 a \\.${cut - 1} · ${fixed} libres`) })).toBeVisible();
  await expect(page.getByRole('heading', { name: new RegExp(`^Las reparte el módem.*192\\.0\\.2\\.${cut} a \\.254 · ${modem} libres`) })).toBeVisible();
  await expect(page.locator('.map span')).toHaveCount(254);
  await expect(page.locator('.timezone.modem .map span').first()).toHaveText(String(cut));
  await expect(page.getByText(/libres de \d/)).toHaveCount(0);
  await page.getByRole('button', { name: 'Libres para fija' }).click();
  await expect(page.locator('tbody tr')).toHaveCount(fixed);
  await expect(page.locator('tbody tr').first()).toContainText('libre para fija');
  await page.getByRole('button', { name: 'Libres del módem' }).click();
  await expect(page.locator('tbody tr')).toHaveCount(modem);
  await expect(page.locator('tbody tr').first()).toContainText('libre del módem');
});

test('si el módem empieza a media decena, cada número sigue en su columna; sin zona del módem no sale vacía', async ({ page, home }) => {
  let cut = '192.0.2.64';
  await page.route('**/api/v1/network/addresses', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), dhcpStart: cut } }));
  await login(page, home);
  await go(page, home, '/network/addresses');
  const x = (n: number) => page.locator('.map span', { hasText: new RegExp(`^${n}$`) }).evaluate((e) => Math.round(e.getBoundingClientRect().left));
  expect(Math.abs((await x(64)) - (await x(4)))).toBeLessThanOrEqual(1);
  cut = '192.0.2.255';
  await go(page, home, '/network/addresses');
  await expect(page.locator('.timezone')).toHaveCount(1);
});

for (const [an, al, cols] of [[390, 844, 10], [834, 1194, 20], [1194, 834, 20], [1440, 900, 40]] as const) test(`la cuadrícula de 254 se lee a ${an} px`, async ({ page, home }) => {
  await page.setViewportSize({ width: an, height: al });
  await login(page, home);
  await go(page, home, '/network/addresses');
  const r = await page.locator('.map span').evaluateAll((l) => ({
    cut: l.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1).map((e) => e.textContent),
    letter: Math.min(...l.map((e) => parseFloat(getComputedStyle(e).fontSize))), width: Math.min(...l.map((e) => e.getBoundingClientRect().width)),
    cols: new Set(l.map((e) => Math.round(e.getBoundingClientRect().left))).size, away: document.documentElement.scrollWidth - innerWidth,
  }));
  expect(r.cut).toEqual([]);
  expect(r.letter).toBeGreaterThanOrEqual(11);
  expect(r.width).toBeGreaterThanOrEqual(24);
  expect(r.cols).toBe(cols);
  expect(r.away).toBeLessThanOrEqual(0);
});
