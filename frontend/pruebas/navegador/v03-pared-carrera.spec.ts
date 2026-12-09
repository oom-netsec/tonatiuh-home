// The first session check and a wall key at once must not leave the wall without its house (found while taking the launch screenshots).
import { expect, test } from './base';

for (const tarde of ['answers 200 late (the key got in first)', 'answers 401 late (it was decided before the key got in)'])
  test(`the wall keeps its session and its house when the first session check ${tarde}`, async ({ page, casa }) => {
    let entradas = 0;
    page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/sesion/pared')) entradas++; });
    await page.route('**/api/v1/sesion', async (r) => {
      if (r.request().method() !== 'GET') return r.fallback();
      if (tarde.includes('401')) { const x = await r.fetch(); await new Promise((ok) => setTimeout(ok, 500)); return r.fulfill({ response: x }); }
      await new Promise((ok) => setTimeout(ok, 500));
      return r.fallback();
    });
    // The house takes a little longer than that check.
    await page.route('**/api/v1/casa/maqueta', async (r) => { await new Promise((ok) => setTimeout(ok, 1000)); await r.fallback(); });
    await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
    await page.goto(`${casa.base}/pared#llave=llave-de-ensayo`);
    await expect(page.locator('.pared')).toBeVisible();
    await page.waitForTimeout(2000);
    expect(entradas).toBe(1); // never thrown out and back in
    await expect(page.locator('.pared .casa')).toBeVisible();
  });

// Audit 0.3.1 F2: a slow house (a Pi taking 3–4 s) keeps the key waiting past the 3 s retry timer.
test('a 401 from the first session check while the key waits for a slow house: no "no access", no second key', async ({ page, casa }) => {
  let entradas = 0, sinAcceso = false;
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/sesion/pared')) entradas++; });
  await page.exposeFunction('sinAcceso', () => { sinAcceso = true; });
  await page.addInitScript(() => {
    new MutationObserver(() => { if (document.querySelector('main h1')?.textContent?.includes('access')) (window as unknown as { sinAcceso: () => void }).sinAcceso(); }).observe(document, { subtree: true, childList: true, characterData: true });
  });
  await page.route('**/api/v1/sesion', async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await r.fetch(); // asked before the key: 401
    await new Promise((ok) => setTimeout(ok, 500));
    return r.fulfill({ response: x });
  });
  await page.route('**/api/v1/casa/maqueta', async (r) => { await new Promise((ok) => setTimeout(ok, 3600)); await r.fallback(); });
  await page.addInitScript(() => { sessionStorage.setItem('tonatiuh.entrada', '1'); localStorage.setItem('tonatiuh.idioma', 'en'); });
  await page.goto(`${casa.base}/pared#llave=llave-de-ensayo`);
  await expect(page.locator('.pared .casa')).toBeVisible({ timeout: 8000 });
  await page.waitForTimeout(1500);
  expect(entradas).toBe(1);
  expect(sinAcceso).toBe(false);
});
