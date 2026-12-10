// 1.20: las tablas se ordenan con clic en el encabezado (asc → desc → sin orden), por valor y no por texto, y el orden se recuerda.
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const column = (page: Page, i: number) => page.locator('table.table tbody tr').evaluateAll((l, i) => l.map((tr) => (tr.children[i] as HTMLElement | undefined)?.innerText.trim() ?? ''), i);
const dbm = (t: string) => Number((/-\d+/.exec(t) ?? ['NaN'])[0]); // la señal: la única cifra negativa de la celda

test('Wi-Fi: la señal ordena por dBm (número), asc y desc, con aria-sort; la tercera vez quita el orden; se recuerda al volver', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const th = page.getByRole('columnheader', { name: /Señal/ });
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'ascending');
  const asc = (await column(page, 1)).map(dbm).filter((x) => !Number.isNaN(x));
  expect(asc).toEqual([...asc].sort((a, b) => a - b));
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const desc = (await column(page, 1)).map(dbm).filter((x) => !Number.isNaN(x));
  expect(desc).toEqual([...desc].sort((a, b) => b - a));
  await go(page, home, '/network/wifi');
  await expect(page.getByRole('columnheader', { name: /Señal/ })).toHaveAttribute('aria-sort', 'descending');
  await page.getByRole('columnheader', { name: /Señal/ }).getByRole('button').click();
  await expect(page.getByRole('columnheader', { name: /Señal/ })).not.toHaveAttribute('aria-sort');
  await expect(page.locator('th[aria-sort]')).toHaveCount(0); // solo la columna ordenada lo lleva
});

test('Equipos: la dirección ordena por IP (192.0.2.9 antes que 192.0.2.10), no como texto', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices');
  const th = page.getByRole('columnheader', { name: /^Dirección/ });
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'ascending');
  const ips = (await column(page, 2)).map((t) => /\d+\.\d+\.\d+\.\d+/.exec(t)?.[0]).filter(Boolean) as string[];
  const value = (ip: string) => ip.split('.').reduce((a, or) => a * 256 + Number(or), 0);
  expect(ips.length).toBeGreaterThan(3);
  expect(ips.map(value)).toEqual([...ips].map(value).sort((a, b) => a - b));
});

test('Switch: «Entra» ordena por número de mayor a menor y cada tabla recuerda lo suyo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  const th = page.getByRole('columnheader', { name: /^Entra/ });
  await th.getByRole('button').click();
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const order = await page.evaluate(() => [localStorage.getItem('tonatiuh.order.switch'), localStorage.getItem('tonatiuh.order.wifi')]);
  expect(JSON.parse(order[0]!)).toEqual({ col: 'enters', dir: 'desc' });
  expect(order[1]).toBe(null);
});

test('teléfono (fichas): el encabezado no se tabula y «Ordenar por» elige columna y sentido', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, home);
  await go(page, home, '/network/wifi');
  for (const b of await page.locator('thead button').all()) expect(await b.getAttribute('tabindex')).toBe('-1');
  await page.getByLabel('Ordenar por').selectOption({ label: 'Señal' });
  await page.getByLabel('Sentido').selectOption('desc');
  await expect(page.getByRole('columnheader', { name: /Señal/ })).toHaveAttribute('aria-sort', 'descending');
  const desc = (await page.locator('table.table tbody tr').evaluateAll((l) => l.map((tr) => (tr.children[1] as HTMLElement).innerText))).map(dbm).filter((x) => !Number.isNaN(x));
  expect(desc).toEqual([...desc].sort((a, b) => b - a));
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(page.getByLabel('Ordenar por')).toHaveCount(0);
  expect(await page.locator('thead button').first().getAttribute('tabindex')).toBe(null);
});

test('bitácora: ordenada, dice que es lo cargado', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/audit-log');
  await expect(page.getByText('Ordena lo cargado, no toda la historia.')).toHaveCount(0);
  await page.getByRole('columnheader', { name: /Quién/ }).getByRole('button').click();
  await expect(page.getByText('Ordena lo cargado, no toda la historia.')).toBeVisible();
});

test('Direcciones: el orden se recuerda, la tercera vez lo quita, y «Vista» empieza por lo más nuevo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/addresses');
  const eq = page.getByRole('columnheader', { name: /^Equipo/ });
  await eq.getByRole('button').click();
  await expect(eq).toHaveAttribute('aria-sort', 'ascending');
  await go(page, home, '/network/addresses');
  await expect(page.getByRole('columnheader', { name: /^Equipo/ })).toHaveAttribute('aria-sort', 'ascending');
  await page.getByRole('columnheader', { name: /^Equipo/ }).getByRole('button').click();
  await page.getByRole('columnheader', { name: /^Equipo/ }).getByRole('button').click();
  await expect(page.locator('th[aria-sort]')).toHaveCount(0);
  const view = page.getByRole('columnheader', { name: /^Vista/ });
  await view.getByRole('button').click();
  await expect(view).toHaveAttribute('aria-sort', 'descending');
});
