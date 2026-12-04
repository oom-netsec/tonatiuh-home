// 1.20: las tablas se ordenan con clic en el encabezado (asc → desc → sin orden), por valor y no por texto, y el orden se recuerda.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test } from './base';

const columna = (page: Page, i: number) => page.locator('table.tabla tbody tr').evaluateAll((l, i) => l.map((tr) => (tr.children[i] as HTMLElement | undefined)?.innerText.trim() ?? ''), i);
const dbm = (t: string) => Number((/-\d+/.exec(t) ?? ['NaN'])[0]); // la señal: la única cifra negativa de la celda

test('Wi-Fi: la señal ordena por dBm (número), asc y desc, con aria-sort; la tercera vez quita el orden; se recuerda al volver', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const th = page.getByRole('columnheader', { name: /Señal/ });
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'ascending');
  const asc = (await columna(page, 1)).map(dbm).filter((x) => !Number.isNaN(x));
  expect(asc).toEqual([...asc].sort((a, b) => a - b));
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const desc = (await columna(page, 1)).map(dbm).filter((x) => !Number.isNaN(x));
  expect(desc).toEqual([...desc].sort((a, b) => b - a));
  await ir(page, casa, '/red/wifi');
  await expect(page.getByRole('columnheader', { name: /Señal/ })).toHaveAttribute('aria-sort', 'descending');
  await page.getByRole('columnheader', { name: /Señal/ }).getByRole('button').click();
  await expect(page.getByRole('columnheader', { name: /Señal/ })).not.toHaveAttribute('aria-sort');
  await expect(page.locator('th[aria-sort]')).toHaveCount(0); // solo la columna ordenada lo lleva
});

test('Equipos: la dirección ordena por IP (192.0.2.9 antes que 192.0.2.10), no como texto', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  const th = page.getByRole('columnheader', { name: /^Dirección/ });
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'ascending');
  const ips = (await columna(page, 2)).map((t) => /\d+\.\d+\.\d+\.\d+/.exec(t)?.[0]).filter(Boolean) as string[];
  const valor = (ip: string) => ip.split('.').reduce((a, o) => a * 256 + Number(o), 0);
  expect(ips.length).toBeGreaterThan(3);
  expect(ips.map(valor)).toEqual([...ips].map(valor).sort((a, b) => a - b));
});

test('Switch: «Entra» ordena por número de mayor a menor y cada tabla recuerda lo suyo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const th = page.getByRole('columnheader', { name: /^Entra/ });
  await th.getByRole('button').click();
  await th.getByRole('button').click();
  await expect(th).toHaveAttribute('aria-sort', 'descending');
  const orden = await page.evaluate(() => [localStorage.getItem('tonatiuh.orden.switch'), localStorage.getItem('tonatiuh.orden.wifi')]);
  expect(JSON.parse(orden[0]!)).toEqual({ col: 'entra', dir: 'desc' });
  expect(orden[1]).toBe(null);
});

test('teléfono (fichas): el encabezado no se tabula y «Ordenar por» elige columna y sentido', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  for (const b of await page.locator('thead button').all()) expect(await b.getAttribute('tabindex')).toBe('-1');
  await page.getByLabel('Ordenar por').selectOption({ label: 'Señal' });
  await page.getByLabel('Sentido').selectOption('desc');
  await expect(page.getByRole('columnheader', { name: /Señal/ })).toHaveAttribute('aria-sort', 'descending');
  const desc = (await page.locator('table.tabla tbody tr').evaluateAll((l) => l.map((tr) => (tr.children[1] as HTMLElement).innerText))).map(dbm).filter((x) => !Number.isNaN(x));
  expect(desc).toEqual([...desc].sort((a, b) => b - a));
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(page.getByLabel('Ordenar por')).toHaveCount(0);
  expect(await page.locator('thead button').first().getAttribute('tabindex')).toBe(null);
});

test('bitácora: ordenada, dice que es lo cargado', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/bitacora');
  await expect(page.getByText('Ordena lo cargado, no toda la historia.')).toHaveCount(0);
  await page.getByRole('columnheader', { name: /Quién/ }).getByRole('button').click();
  await expect(page.getByText('Ordena lo cargado, no toda la historia.')).toBeVisible();
});

test('Direcciones: el orden se recuerda, la tercera vez lo quita, y «Vista» empieza por lo más nuevo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const eq = page.getByRole('columnheader', { name: /^Equipo/ });
  await eq.getByRole('button').click();
  await expect(eq).toHaveAttribute('aria-sort', 'ascending');
  await ir(page, casa, '/red/direcciones');
  await expect(page.getByRole('columnheader', { name: /^Equipo/ })).toHaveAttribute('aria-sort', 'ascending');
  await page.getByRole('columnheader', { name: /^Equipo/ }).getByRole('button').click();
  await page.getByRole('columnheader', { name: /^Equipo/ }).getByRole('button').click();
  await expect(page.locator('th[aria-sort]')).toHaveCount(0);
  const vista = page.getByRole('columnheader', { name: /^Vista/ });
  await vista.getByRole('button').click();
  await expect(vista).toHaveAttribute('aria-sort', 'descending');
});
