// Search over the two columns of the comparison (wave 1, 2026-12-01).
import type { Page } from '@playwright/test';
import { login, expect, go, test, type Home } from './base';

const ROWS = (n: number) => [
  { t: 'same', a: 'hostname SW', b: 'hostname SW' }, { t: 'same', a: 'interface GigabitEthernet0/1', b: 'interface GigabitEthernet0/1' }, { t: 'change', a: ' switchport access vlan 1', b: ' switchport access vlan 20' },
  { t: 'same', a: 'enable secret ‹hidden 3fa1›', b: 'enable secret ‹hidden 3fa1›' }, { t: 'add', a: null, b: ' VLAN de visitas' }, ...Array.from({ length: n }, (_, k) => ({ t: 'same', a: `linea ${k}`, b: `linea ${k}` })), { t: 'remove', a: 'vlan 99 final', b: null },
].map((f, i) => ({ ...f, na: f.a === null ? null : i + 1, nb: f.b === null ? null : i + 1 }));
async function opens(page: Page, home: Home, rows = ROWS(200)) {
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', rows, account: { same: rows.length - 3, changes: 1, removes: 1, adds: 1 } } }));
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  await page.getByRole('search').waitFor();
}
const field = (p: Page) => p.getByRole('textbox', { name: 'Buscar en las dos' });
const said = (p: Page) => p.locator('#dicho-busca');

test('Ctrl+F lleva al buscador; cuenta cada lado; Enter y Mayús Enter mueven las dos columnas; Esc lo limpia', async ({ page, home }) => {
  await opens(page, home);
  await page.keyboard.press('Control+f');
  await expect(field(page)).toBeFocused();
  await page.keyboard.type('vlan');
  await expect(said(page)).toContainText('2 a la izquierda, 2 a la derecha.');
  await expect(said(page)).toContainText('Coincidencia 1 de 3, línea 3.');
  await page.keyboard.press('Enter');
  await expect(said(page)).toContainText('Coincidencia 2 de 3, línea 5.');
  await page.keyboard.press('Enter');
  await expect(said(page)).toContainText('Coincidencia 3 de 3, línea 206.');
  await expect(page.locator('.r.here')).toBeInViewport();
  await page.keyboard.press('Enter'); // wraps around
  await page.keyboard.press('Shift+Enter');
  await expect(said(page)).toContainText('Coincidencia 3 de 3');
  await page.keyboard.press('Escape');
  await expect(field(page)).toHaveValue('');
  await expect(page.locator('.h')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('region', { name: /contra/ })).toBeFocused();
});

test('mayúsculas, expresión y errores dichos en calma', async ({ page, home }) => {
  await opens(page, home);
  await field(page).fill('VLAN');
  await expect(said(page)).toContainText('2 a la izquierda, 2 a la derecha.');
  await page.getByRole('button', { name: 'Distinguir mayúsculas' }).click();
  await expect(said(page)).toContainText('0 a la izquierda, 1 a la derecha.');
  await page.getByRole('button', { name: 'Distinguir mayúsculas' }).click();
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await field(page).fill('vlan \\d{2}$');
  await expect(said(page)).toContainText('0 a la izquierda, 1 a la derecha.');
  await field(page).fill('vlan (');
  await expect(said(page)).toContainText('no es válida');
  await expect(field(page)).toHaveAttribute('aria-invalid', 'true');
  await field(page).fill('zzz');
  await expect(said(page)).toContainText('Nada coincide.');
});

test('una expresión que explota no traba la página: se corta y se puede seguir', async ({ page, home }) => {
  await opens(page, home, [...ROWS(5), { t: 'same', a: `${'a'.repeat(60)}!`, b: 'x', na: 300, nb: 300 }]);
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await field(page).fill('(a+)+$');
  const t0 = Date.now();
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)))); // keeps painting
  expect(Date.now() - t0).toBeLessThan(1000);
  await expect(said(page)).toContainText('tarda demasiado', { timeout: 6000 });
  await field(page).fill('vlan');
  await expect(said(page)).toContainText('2 a la izquierda, 2 a la derecha.');
});

test('lo tapado no se halla; lo demás de su línea, sí', async ({ page, home }) => {
  await opens(page, home);
  for (const q of ['hidden', '3fa1', '‹']) { await field(page).fill(q); await expect(said(page)).toContainText('Nada coincide.'); }
  await field(page).fill('enable secret');
  await expect(said(page)).toContainText('1 a la izquierda, 1 a la derecha.');
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await field(page).fill('secret .*[0-9a-f]{4}');
  await expect(said(page)).toContainText('Nada coincide.');
});

test('el resaltado se ve sin tapar el color de la diferencia', async ({ page, home }) => {
  await opens(page, home);
  const before = await page.locator('.r.change .b mark').first().evaluate((e) => getComputedStyle(e).backgroundColor);
  await field(page).fill('vlan 20');
  const m = page.locator('.r.change .b mark.h').first();
  await expect(m).toBeVisible();
  expect(await m.evaluate((e) => getComputedStyle(e).backgroundColor)).toBe(before);
  expect(await m.evaluate((e) => getComputedStyle(e).boxShadow)).not.toBe('none');
  expect(await page.locator('.r.add .b').evaluate((e) => getComputedStyle(e).backgroundColor)).toBe('rgb(18, 33, 15)');
});

test('solo lo que coincide, solo, y junto con solo diferencias', async ({ page, home }) => {
  await opens(page, home);
  await field(page).fill('linea 7');
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await expect(page.locator('.r')).toHaveCount(11); // line 7 and 70…79; each one is its own heading
  await field(page).fill('vlan');
  await expect(page.locator('.r')).toHaveCount(5); // 3 and the two that head them
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  await field(page).fill('hostname');
  await expect(page.locator('.r')).toHaveCount(0);
  await page.locator('.gap').click(); // shows everything
  await expect(page.locator('.r')).toHaveCount(206);
});

for (const [an, al] of [[390, 844], [834, 1194]] as const) test(`a ${an} px se usa entero, sin desbordar, y un lector lo oye`, async ({ page, home }) => {
  await page.setViewportSize({ width: an, height: al });
  await opens(page, home);
  await field(page).fill('vlan');
  await page.getByRole('button', { name: 'Coincidencia siguiente (Enter)' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Coincidencia 2 de 3' })).toBeVisible();
  await expect(page.locator('.r.here .h').first()).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  for (const n of ['Distinguir mayúsculas', 'Expresión regular', 'Solo lo que coincide']) await expect(page.getByRole('button', { name: n })).toBeInViewport();
});

test('el buscador en inglés', async ({ page, home }) => {
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', rows: ROWS(3), account: { same: 5, changes: 1, removes: 1, adds: 1 } } }));
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  await page.getByRole('textbox', { name: 'Search both' }).fill('vlan');
  await expect(said(page)).toContainText('2 on the left, 2 on the right. Match 1 of 3, line 3.');
});


test('los dos filtros sin cruce lo dicen', async ({ page, home }) => {
  await opens(page, home);
  await field(page).fill('hostname');
  await expect(said(page)).toContainText('1 a la izquierda');
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await expect(said(page)).toContainText('Coincide, pero en ninguna línea distinta.');
});

test('un salto que llega tarde no deshace el que la persona ya hizo: Mayús Enter al último se queda en el último', async ({ page, home }) => {
  // Frames late on purpose, as on a busy machine: the first-match jump of a new result must not land after the person's own jump.
  await page.addInitScript(() => { const raf = window.requestAnimationFrame.bind(window); window.requestAnimationFrame = (f) => { setTimeout(() => raf(f), 400); return 0; }; });
  await opens(page, home, ROWS(2000) as never);
  await field(page).fill('linea');
  await expect(said(page)).toContainText('a la izquierda');
  await page.keyboard.press('Shift+Enter');
  await expect(said(page)).toContainText(/Coincidencia 2,?000 de 2,?000/);
  await page.waitForTimeout(1200); // the late frame has come and gone
  await expect(said(page)).toContainText(/Coincidencia 2,?000 de 2,?000/);
  await expect(page.locator('.r.here .h').first()).toBeInViewport();
});
