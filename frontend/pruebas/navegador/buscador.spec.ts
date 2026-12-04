// Buscador sobre las dos columnas de la comparación (ola 1, 2026-12-01).
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, type Casa } from './base';

const FILAS = (n: number) => [
  { t: 'igual', a: 'hostname SW', b: 'hostname SW' }, { t: 'igual', a: 'interface GigabitEthernet0/1', b: 'interface GigabitEthernet0/1' }, { t: 'cambia', a: ' switchport access vlan 1', b: ' switchport access vlan 20' },
  { t: 'igual', a: 'enable secret ‹oculto 3fa1›', b: 'enable secret ‹oculto 3fa1›' }, { t: 'agrega', a: null, b: ' VLAN de visitas' }, ...Array.from({ length: n }, (_, k) => ({ t: 'igual', a: `linea ${k}`, b: `linea ${k}` })), { t: 'quita', a: 'vlan 99 final', b: null },
].map((f, i) => ({ ...f, na: f.a === null ? null : i + 1, nb: f.b === null ? null : i + 1 }));
async function abre(page: Page, casa: Casa, filas = FILAS(200)) {
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', filas, cuenta: { igual: filas.length - 3, cambia: 1, quita: 1, agrega: 1 } } }));
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  await page.getByRole('search').waitFor();
}
const campo = (p: Page) => p.getByRole('textbox', { name: 'Buscar en las dos' });
const dicho = (p: Page) => p.locator('#dicho-busca');

test('Ctrl+F lleva al buscador; cuenta cada lado; Enter y Mayús Enter mueven las dos columnas; Esc lo limpia', async ({ page, casa }) => {
  await abre(page, casa);
  await page.keyboard.press('Control+f');
  await expect(campo(page)).toBeFocused();
  await page.keyboard.type('vlan');
  await expect(dicho(page)).toContainText('2 a la izquierda, 2 a la derecha.');
  await expect(dicho(page)).toContainText('Coincidencia 1 de 3, línea 3.');
  await page.keyboard.press('Enter');
  await expect(dicho(page)).toContainText('Coincidencia 2 de 3, línea 5.');
  await page.keyboard.press('Enter');
  await expect(dicho(page)).toContainText('Coincidencia 3 de 3, línea 206.');
  await expect(page.locator('.r.aqui')).toBeInViewport();
  await page.keyboard.press('Enter'); // da la vuelta
  await page.keyboard.press('Shift+Enter');
  await expect(dicho(page)).toContainText('Coincidencia 3 de 3');
  await page.keyboard.press('Escape');
  await expect(campo(page)).toHaveValue('');
  await expect(page.locator('.h')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('region', { name: /contra/ })).toBeFocused();
});

test('mayúsculas, expresión y errores dichos en calma', async ({ page, casa }) => {
  await abre(page, casa);
  await campo(page).fill('VLAN');
  await expect(dicho(page)).toContainText('2 a la izquierda, 2 a la derecha.');
  await page.getByRole('button', { name: 'Distinguir mayúsculas' }).click();
  await expect(dicho(page)).toContainText('0 a la izquierda, 1 a la derecha.');
  await page.getByRole('button', { name: 'Distinguir mayúsculas' }).click();
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await campo(page).fill('vlan \\d{2}$');
  await expect(dicho(page)).toContainText('0 a la izquierda, 1 a la derecha.');
  await campo(page).fill('vlan (');
  await expect(dicho(page)).toContainText('no es válida');
  await expect(campo(page)).toHaveAttribute('aria-invalid', 'true');
  await campo(page).fill('zzz');
  await expect(dicho(page)).toContainText('Nada coincide.');
});

test('una expresión que explota no traba la página: se corta y se puede seguir', async ({ page, casa }) => {
  await abre(page, casa, [...FILAS(5), { t: 'igual', a: `${'a'.repeat(60)}!`, b: 'x', na: 300, nb: 300 }]);
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await campo(page).fill('(a+)+$');
  const t0 = Date.now();
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)))); // sigue pintando
  expect(Date.now() - t0).toBeLessThan(1000);
  await expect(dicho(page)).toContainText('tarda demasiado', { timeout: 6000 });
  await campo(page).fill('vlan');
  await expect(dicho(page)).toContainText('2 a la izquierda, 2 a la derecha.');
});

test('lo tapado no se halla; lo demás de su línea, sí', async ({ page, casa }) => {
  await abre(page, casa);
  for (const q of ['oculto', '3fa1', '‹']) { await campo(page).fill(q); await expect(dicho(page)).toContainText('Nada coincide.'); }
  await campo(page).fill('enable secret');
  await expect(dicho(page)).toContainText('1 a la izquierda, 1 a la derecha.');
  await page.getByRole('button', { name: 'Expresión regular' }).click();
  await campo(page).fill('secret .*[0-9a-f]{4}');
  await expect(dicho(page)).toContainText('Nada coincide.');
});

test('el resaltado se ve sin tapar el color de la diferencia', async ({ page, casa }) => {
  await abre(page, casa);
  const antes = await page.locator('.r.cambia .b mark').first().evaluate((e) => getComputedStyle(e).backgroundColor);
  await campo(page).fill('vlan 20');
  const m = page.locator('.r.cambia .b mark.h').first();
  await expect(m).toBeVisible();
  expect(await m.evaluate((e) => getComputedStyle(e).backgroundColor)).toBe(antes);
  expect(await m.evaluate((e) => getComputedStyle(e).boxShadow)).not.toBe('none');
  expect(await page.locator('.r.agrega .b').evaluate((e) => getComputedStyle(e).backgroundColor)).toBe('rgb(18, 33, 15)');
});

test('solo lo que coincide, solo, y junto con solo diferencias', async ({ page, casa }) => {
  await abre(page, casa);
  await campo(page).fill('linea 7');
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await expect(page.locator('.r')).toHaveCount(11); // linea 7 y 70…79; cada una se encabeza sola
  await campo(page).fill('vlan');
  await expect(page.locator('.r')).toHaveCount(5); // 3 y las dos que las encabezan
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  await campo(page).fill('hostname');
  await expect(page.locator('.r')).toHaveCount(0);
  await page.locator('.hueco').click(); // enseña todo
  await expect(page.locator('.r')).toHaveCount(206);
});

for (const [an, al] of [[390, 844], [834, 1194]] as const) test(`a ${an} px se usa entero, sin desbordar, y un lector lo oye`, async ({ page, casa }) => {
  await page.setViewportSize({ width: an, height: al });
  await abre(page, casa);
  await campo(page).fill('vlan');
  await page.getByRole('button', { name: 'Coincidencia siguiente (Enter)' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Coincidencia 2 de 3' })).toBeVisible();
  await expect(page.locator('.r.aqui .h').first()).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  for (const n of ['Distinguir mayúsculas', 'Expresión regular', 'Solo lo que coincide']) await expect(page.getByRole('button', { name: n })).toBeInViewport();
});

test('el buscador en inglés', async ({ page, casa }) => {
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', filas: FILAS(3), cuenta: { igual: 5, cambia: 1, quita: 1, agrega: 1 } } }));
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  await page.getByRole('textbox', { name: 'Search both' }).fill('vlan');
  await expect(dicho(page)).toContainText('2 on the left, 2 on the right. Match 1 of 3, line 3.');
});


test('los dos filtros sin cruce lo dicen', async ({ page, casa }) => {
  await abre(page, casa);
  await campo(page).fill('hostname');
  await expect(dicho(page)).toContainText('1 a la izquierda');
  await page.getByRole('button', { name: 'Solo diferencias' }).click();
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await expect(dicho(page)).toContainText('Coincide, pero en ninguna línea distinta.');
});
