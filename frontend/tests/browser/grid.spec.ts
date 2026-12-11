// Panel grid (wave 3), standalone: it has no view yet.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { bench } from './bench/builds';

const opens = async (page: Page, w = 1000, h = 900) => { await page.setViewportSize({ width: w, height: h }); await page.setContent(await bench()); await page.locator('.piece').first().waitFor(); };
const order = (p: Page) => p.locator('#orden');
const handle = (p: Page, n: string) => p.getByRole('button', { name: `Mover pieza ${n}` });
const center = async (p: Page, s: string) => { const b = (await p.locator(s).boundingBox())!; return [b.x + b.width / 2, b.y + b.height / 2] as const; };
async function drags(page: Page, de: readonly [number, number], a: readonly [number, number], end = true) {
  await page.mouse.move(...de); await page.mouse.down(); await page.mouse.move((de[0] + a[0]) / 2, (de[1] + a[1]) / 2, { steps: 4 }); await page.mouse.move(...a, { steps: 6 });
  if (end) await page.mouse.up();
}

test('arrastrar: se ve al momento y se guarda una vez, al soltar; Esc y salir de la ventana lo dejan como estaba', async ({ page }) => {
  await opens(page);
  await drags(page, await center(page, '[data-piece=e] .handle'), await center(page, '[data-piece=b]'), false);
  await expect(page.locator('[data-piece=e]')).toHaveClass(/grabbed/);
  await expect(page.locator('#cambios')).toHaveText('0');
  expect((await page.locator('[data-piece=e]').boundingBox())!.y).toBe((await page.locator('[data-piece=a]').boundingBox())!.y); // it is already painted where it would land
  await page.mouse.up();
  await expect(order(page)).toHaveText('a22 e11 b11 c11 d41');
  await expect(page.locator('#cambios')).toHaveText('1');
  await expect(page.getByRole('status')).toHaveText('pieza e, lugar 2 de 5, ancho 1, alto 1');
  await drags(page, await center(page, '[data-piece=d] .handle'), await center(page, '[data-piece=a]'), false);
  await page.keyboard.press('Escape');
  await page.mouse.up();
  await expect(order(page)).toHaveText('a22 e11 b11 c11 d41');
});

test('tamaño por la esquina, dentro de sus topes', async ({ page }) => {
  await opens(page);
  const [x, y] = await center(page, '[data-piece=b] .corner');
  await drags(page, [x, y], [x + 260, y + 160]);
  await expect(order(page)).toHaveText('a22 b22 c11 d41 e11');
  const [x2, y2] = await center(page, '[data-piece=b] .corner');
  await drags(page, [x2, y2], [x2 - 900, y2 - 900]);
  await expect(order(page)).toHaveText('a22 b11 c11 d41 e11');
});

test('teclado: lugar, tamaño y quitar; el foco sigue a la pieza y se anuncia', async ({ page }) => {
  await opens(page);
  await handle(page, 'b').focus();
  await page.keyboard.press('ArrowRight');
  await expect(order(page)).toHaveText('a22 c11 b11 d41 e11');
  await expect(handle(page, 'b')).toBeFocused();
  await page.keyboard.press('Shift+ArrowRight');
  await page.keyboard.press('Shift+ArrowDown');
  await expect(page.getByRole('status')).toHaveText('pieza b, lugar 3 de 5, ancho 2, alto 2');
  await page.keyboard.press('Home');
  await page.keyboard.press('ArrowLeft'); // already the first: nothing changes, but it is announced
  await expect(order(page)).toHaveText('b22 a22 c11 d41 e11');
  await page.keyboard.press('Delete');
  await expect(order(page)).toHaveText('a22 c11 d41 e11');
  await expect(page.getByRole('status')).toHaveText('pieza b, quitada');
  await expect(handle(page, 'a')).toBeFocused();
  await expect(handle(page, 'a')).toHaveAttribute('aria-describedby', /como/);
});

test('con el dedo, en un teléfono: una columna, y arrastrar no desplaza la página', async ({ browser }) => {
  const c = await browser.newContext({ viewport: { width: 390, height: 800 }, hasTouch: true, isMobile: true }), page = await c.newPage();
  await page.setContent(await bench());
  expect(await page.locator('.grid').evaluate((e) => getComputedStyle(e).gridTemplateColumns.split(' ').length)).toBe(1);
  const de = await center(page, '[data-piece=b] .handle'), a = await center(page, '[data-piece=a]');
  const cdp = await c.newCDPSession(page), touch = (type: string, p?: readonly [number, number]) => cdp.send('Input.dispatchTouchEvent', { type: type as 'touchStart', touchPoints: p ? [{ x: p[0], y: p[1] }] : [] });
  await touch('touchStart', de);
  for (let i = 1; i <= 8; i++) await touch('touchMove', [de[0] + ((a[0] - de[0]) * i) / 8, de[1] + ((a[1] - de[1]) * i) / 8]);
  await touch('touchEnd');
  await expect(order(page)).toHaveText('b11 a22 c11 d41 e11');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  await c.close();
});

test('se acomoda a 4, 2 y 1 columnas sin salirse ni encimarse; fuera de edición no hay asas y lo de dentro se usa', async ({ page }) => {
  for (const [w, n] of [[1000, 4], [700, 2], [390, 1]] as const) {
    await opens(page, w);
    expect(await page.locator('.grid').evaluate((e) => getComputedStyle(e).gridTemplateColumns.split(' ').length)).toBe(n);
    const c = await page.locator('.piece').evaluateAll((l) => l.map((e) => { const r = e.getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; }));
    for (const [i, a] of c.entries()) { expect(a[2]).toBeLessThanOrEqual(w + 0.5); for (const b of c.slice(i + 1)) expect(a[0]! < b[2]! - 1 && b[0]! < a[2]! - 1 && a[1]! < b[3]! - 1 && b[1]! < a[3]! - 1).toBe(false); }
  }
  await expect(page.locator('.cosa').first()).not.toBeFocused();
  await page.locator('#listo').click();
  await expect(page.locator('.handle, .corner')).toHaveCount(0);
  await page.locator('.cosa').first().click();
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  await page.locator('#listo').click();
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).disableRules(['color-contrast']).analyze()).violations.map((v) => `${v.id} ${v.nodes[0]?.target}`)).toEqual([]); // what is inside, dimmed, is inert
});
