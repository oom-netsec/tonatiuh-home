// 0.5 audit (A1, A2): a jump in the backup comparison lands where it stays, whenever the IntersectionObserver reports (a slow phone
// reports late) and whenever the rows get their real height, also on a browser without scroll anchoring (Safari): `overflow-anchor:
// none` on the list makes Chromium behave like it.
import type { Page } from '@playwright/test';
import { login, expect, go, test, type Home } from './base';

async function jumpToLast(page: Page, home: Home) {
  // Long values: at 390 px every row wraps, so a row's real height is never the one-line estimate.
  const rows = Array.from({ length: 3003 }, (_, k) => ({ t: k % 9 ? 'same' : 'change', a: `    "clave_${k}": "valor ${k} con un texto largo que no cabe en una línea",`, b: `    "clave_${k}": "valor ${k % 9 ? k : -k} con un texto largo que no cabe en una línea",`, na: k + 1, nb: k + 1 }));
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', rows, account: { same: 2669, changes: 334, removes: 0, adds: 0 } } }));
  await page.setViewportSize({ width: 390, height: 844 });
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  await page.locator('.lines').evaluate((e) => e.style.setProperty('overflow-anchor', 'none'));
  await page.waitForTimeout(3500); // the first observer reports are in, even late ones
  await page.getByRole('textbox', { name: 'Buscar en las dos' }).fill('valor');
  await expect(page.locator('#dicho-busca')).toContainText('a la izquierda');
  await page.keyboard.press('Shift+Enter'); // to the last match, far below and at the top of its block: the block above is not painted yet
  const hit = page.locator('.r.here');
  await expect(hit).toHaveAttribute('data-i', '3002');
  return { hit, top: () => hit.evaluate((e) => Math.round(e.getBoundingClientRect().top - e.closest('.lines')!.getBoundingClientRect().top)) };
}

test('A1: the match does not move when the observer reports late (no scroll anchoring)', async ({ page, home, complaints }) => {
  await page.addInitScript(() => { // every IntersectionObserver report arrives 3 s late
    const Real = window.IntersectionObserver;
    window.IntersectionObserver = class extends Real { constructor(cb: IntersectionObserverCallback, o?: IntersectionObserverInit) { super((l, s) => setTimeout(() => cb(l, s), 3000), o); } };
  });
  const { hit, top } = await jumpToLast(page, home);
  await expect(hit).toBeInViewport();
  await page.waitForTimeout(500); // the recentring is over
  const before = await top();
  await page.waitForTimeout(3500); // now the observer reports and paints what is around
  expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(2);
  await expect(hit).toBeInViewport();
  expect(complaints).toEqual([]);
});

test('A2: the first scroll of a jump already lands where it stays: nothing near it is laid out or painted later (no scroll anchoring)', async ({ page, home, complaints }) => {
  // No timing in it: after the app's first scrollIntoView to a row, its recentring calls for that row are ignored, so a late change
  // cannot be hidden; the second reading waits for the observer's next report after the jump (what paints neighbouring blocks)
  // and two frames more (what lays out rows that are on screen). Rows laid out late (content-visibility) or a block painted late
  // (no pre-paint of the block above) move the match in between, however fast or slow the machine is.
  await page.addInitScript(() => {
    type W = { landing: Record<string, { first: number; reports: number }>; reports: number };
    const w = window as unknown as W, real = Element.prototype.scrollIntoView, Real = window.IntersectionObserver;
    w.landing = {}; w.reports = 0;
    window.IntersectionObserver = class extends Real { constructor(cb: IntersectionObserverCallback, o?: IntersectionObserverInit) { super((l, s) => { cb(l, s); w.reports++; }, o); } };
    Element.prototype.scrollIntoView = function (o?: boolean | ScrollIntoViewOptions) {
      const i = (this as HTMLElement).dataset.i, box = this.closest('.lines');
      if (i !== undefined && w.landing[i]) return; // a recentre: ignored
      real.call(this, o);
      if (i !== undefined && box) w.landing[i] = { first: Math.round(this.getBoundingClientRect().top - box.getBoundingClientRect().top), reports: w.reports };
    };
  });
  const { hit, top } = await jumpToLast(page, home);
  await expect.poll(() => page.evaluate(() => { const w = window as unknown as { landing: Record<string, { reports: number }>; reports: number }; return w.reports > (w.landing['3002']?.reports ?? Infinity); })).toBe(true);
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  const first = await page.evaluate(() => (window as unknown as { landing: Record<string, { first: number }> }).landing['3002']!.first);
  expect(Math.abs((await top()) - first)).toBeLessThan(2);
  await expect(hit).toBeInViewport();
  expect(complaints).toEqual([]);
});
