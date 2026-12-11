// Performance: runs last, alone (the «performance» project in playwright.config.ts), because it measures long tasks and with other tests at once the shared machine stretches them.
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

test('8,000 líneas en un teléfono lento: teclear, filtrar y saltar al final sin trabarse', async ({ page, home }) => {
  test.setTimeout(120_000);
  const rows = [...ROWS(0), ...Array.from({ length: 8000 }, (_, k) => ({ t: k % 9 ? 'same' : 'change', a: `    "clave_${k}": "valor ${k}",`, b: `    "clave_${k}": "valor ${k % 9 ? k : -k}",`, na: k + 9, nb: k + 9 }))];
  await page.setViewportSize({ width: 390, height: 844 });
  await opens(page, home, rows as never);
  await page.waitForTimeout(3000);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  await page.evaluate(() => { (window as any).long = []; new PerformanceObserver((l) => { for (const e of l.getEntries()) (window as any).long.push(Math.round(e.duration)); }).observe({ type: 'longtask' }); });
  await field(page).pressSequentially('valor', { delay: 40 });
  await expect(said(page)).toContainText(/5,?000 a la izquierda/, { timeout: 20_000 });
  await page.keyboard.press('Shift+Enter'); // to the last one
  await expect(page.locator('.r.here .h').first()).toBeInViewport({ timeout: 20_000 });
  await page.waitForTimeout(800);
  await expect(page.locator('.r.here')).toBeInViewport(); // and it stays there
  expect(await page.locator('.r').count()).toBeLessThan(1000);
  await page.locator('.lines').evaluate((e) => e.scrollTo(0, 0));
  await expect(page.locator('.r[data-i="0"]')).toBeInViewport();
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await page.waitForTimeout(1500);
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await page.waitForTimeout(3000);
  const long: number[] = await page.evaluate(() => (window as any).long);
  console.log('tareas largas', JSON.stringify(long.sort((a, b) => b - a).slice(0, 6)));
  expect(Math.max(0, ...long)).toBeLessThan(700);
});
