// 0.4: the routes are English. What 0.3 left in browsers still works: a wall paired at /pared#llave=…, a bookmark, a saved theme.
import { expect, test } from './base';

test('a wall paired under 0.3 opens with its key and shows the 0.4 address', async ({ page, home }) => {
  let key = '';
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/session/wall')) key = (r.postDataJSON() as { key: string }).key; });
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(`${home.base}/pared#llave=old-wall-key`);
  await expect(page.locator('.wall')).toBeVisible();
  expect(key).toBe('old-wall-key');
  await expect(page).toHaveURL(/\/wall$/);
});

test('a 0.3 bookmark opens its page under the English route', async ({ page, home }) => {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(`${home.base}/equipos/en-tu-red`);
  await expect(page).toHaveURL(/\/devices\/on-your-network$/);
});

test('a theme saved under 0.3 is the one the page uses', async ({ page, home }) => {
  await page.addInitScript(() => { sessionStorage.setItem('tonatiuh.intro', '1'); localStorage.setItem('tonatiuh.tema', 'marfil'); });
  await page.goto(`${home.base}/`);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'ivory');
  expect(await page.evaluate(() => [localStorage.getItem('tonatiuh.theme'), localStorage.getItem('tonatiuh.tema')])).toEqual(['ivory', null]);
});
