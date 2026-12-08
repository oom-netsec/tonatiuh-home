// 0.3: English is the canonical language. With no saved choice, the panel starts in English unless the browser asks for Spanish.
import { expect, test } from './base';

for (const [locale, entrar, lang] of [['fr-FR', 'Sign in', 'en-US'], ['en-GB', 'Sign in', 'en-US'], ['es-MX', 'Entrar', 'es-MX']] as const)
  test(`no saved choice, browser in ${locale}: the sign-in page is in ${lang.slice(0, 2)}`, async ({ browser, casa }) => {
    const c = await browser.newContext({ locale }), page = await c.newPage();
    await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
    await page.goto(`${casa.base}/`);
    await expect(page.getByRole('button', { name: entrar })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', lang);
    await c.close();
  });

test('a saved choice wins over the browser', async ({ browser, casa }) => {
  const c = await browser.newContext({ locale: 'fr-FR' }), page = await c.newPage();
  await page.addInitScript(() => { sessionStorage.setItem('tonatiuh.entrada', '1'); localStorage.setItem('tonatiuh.idioma', 'es'); });
  await page.goto(`${casa.base}/`);
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  await c.close();
});

test('first start opens in English and still asks for the language', async ({ browser, casa }) => {
  await casa.sim({ primerArranque: true });
  const c = await browser.newContext({ locale: 'de-DE' }), page = await c.newPage();
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(`${casa.base}/`);
  await expect(page.getByRole('heading', { name: 'First start' })).toBeVisible();
  await page.getByLabel('One-time code').fill('ABCD2345');
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByRole('radio', { name: 'English' })).toBeChecked();
  await page.getByRole('radio', { name: 'Español' }).check();
  await expect(page.getByRole('heading', { name: 'Primer arranque' })).toBeVisible();
  await c.close();
});
