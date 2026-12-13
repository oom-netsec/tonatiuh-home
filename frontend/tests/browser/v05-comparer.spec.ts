// 0.5 audit: a jump in the backup comparison lands where it stays, whenever the IntersectionObserver reports (a slow phone reports late).
import { login, expect, go, test } from './base';

test('jump to the last match: the match does not move when the observer reports late', async ({ page, home, complaints }) => {
  // Every IntersectionObserver report arrives 3 s late.
  await page.addInitScript(() => {
    const Real = window.IntersectionObserver;
    window.IntersectionObserver = class extends Real { constructor(cb: IntersectionObserverCallback, o?: IntersectionObserverInit) { super((l, s) => setTimeout(() => cb(l, s), 3000), o); } };
  });
  const rows = Array.from({ length: 3003 }, (_, k) => ({ t: k % 9 ? 'same' : 'change', a: `    "clave_${k}": "valor ${k}",`, b: `    "clave_${k}": "valor ${k % 9 ? k : -k}",`, na: k + 1, nb: k + 1 }));
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', rows, account: { same: 2669, changes: 334, removes: 0, adds: 0 } } }));
  await page.setViewportSize({ width: 390, height: 844 });
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  await page.waitForTimeout(3500); // the first reports are in
  const hit = page.locator('.r.here');
  const top = () => hit.evaluate((e) => Math.round(e.getBoundingClientRect().top - e.closest('.lines')!.getBoundingClientRect().top));
  await page.getByRole('textbox', { name: 'Buscar en las dos' }).fill('valor');
  await expect(page.locator('#dicho-busca')).toContainText('a la izquierda');
  await page.keyboard.press('Shift+Enter'); // to the last match, far below and at the top of its block: the block above it is not painted yet
  await expect(hit).toHaveAttribute('data-i', '3002');
  await expect(hit).toBeInViewport();
  await page.waitForTimeout(500);
  const before = await top();
  await page.waitForTimeout(3500); // now the observer reports and paints what is around
  expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(2);
  await expect(hit).toBeInViewport();
  expect(complaints).toEqual([]);
});
