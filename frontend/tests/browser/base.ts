import type { AddressInfo } from 'node:net';
import type { Server } from 'node:http';
import { expect, test as t, type Page } from '@playwright/test';
import { create } from '../../simulator/server.mjs';
import { serve } from '../../tools/serve.mjs';

export interface Home { base: string; sim: (c: object) => Promise<any> }
const opens = (s: Server) => new Promise<number>((ok) => s.listen(0, '127.0.0.1', () => ok((s.address() as AddressInfo).port)));
const closes = (s: Server) => new Promise<void>((ok) => { s.closeAllConnections(); s.close(() => ok()); });

/** Each test with its own simulator and server (with the real CSP): nobody moves another's data. */
export const test = t.extend<{ home: Home; complaints: string[] }>({
  home: async ({ page }, use) => {
    const a = create().server as Server, pa = await opens(a), w = serve(`http://127.0.0.1:${pa}`) as Server, pw = await opens(w);
    await use({ base: `http://localhost:${pw}`, sim: async (c) => (await fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(c) })).json() });
    await page.unrouteAll({ behavior: 'ignoreErrors' }); // a half-done route is not a failure
    await closes(w);
    await closes(a);
  },
  complaints: async ({ page }, use) => {
    const q: string[] = [];
    page.on('console', (m) => { if (m.type() === 'error' && !/status of 4\d\d/.test(m.text())) q.push(m.text()); });
    page.on('pageerror', (e) => q.push(`pageerror: ${e.message}`));
    await use(q);
  },
});
export { expect } from '@playwright/test';

export async function login(page: Page, home: Home, user: 'admin' | 'viewer' = 'admin', prefs: object = {}) {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(`${home.base}/`);
  await page.evaluate(async ([u, p]) => {
    const h = { 'content-type': 'application/json' };
    // the viewer account's user name is «lector»
    await fetch('/api/v1/session', { method: 'POST', headers: h, body: JSON.stringify({ user: u === 'viewer' ? 'lector' : u, password: 'x' }) });
    await fetch('/api/v1/session/preferences', { method: 'PUT', headers: h, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: false, ...(p as object) }) });
  }, [user, prefs] as const);
}

export const go = async (page: Page, home: Home, path: string) => { await page.goto(home.base + path); await page.locator('h1').first().waitFor(); };
export const uid = (n: number) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;
export const ROUTES = ['/', '/network', '/network/switch', '/network/wifi', '/network/distance', '/network/neighbors', '/network/addresses', '/devices', '/devices/pending', '/devices/on-your-network', '/devices/presence', '/network/record/00:00:5e:00:53:18', '/devices/connectors', '/devices/connectors/add', '/settings/floor-plan', '/devices/guides', '/devices/new', `/devices/${uid(16)}`, '/cameras', '/operations', '/operations/incidents', '/operations/timeline', '/operations/backups', '/operations/changes', '/operations/audit', '/network/switch/template?port=Gi0%2F16&template=pc', '/operations/audit-log', '/operations/provider', '/operations/power', '/operations/metrics', '/operations/trends', '/operations/report', '/network/scheduled-changes', '/panels', '/settings', '/settings/users', '/settings/sessions', '/settings/wall', '/settings/sources', '/settings/import', '/settings/about', '/wall'];

/** The port's two menus: open and pick. */
export async function send(page: Page, menu: 'Acciones rápidas' | 'Configs' | 'Quick actions', action: string) {
  await page.getByRole('button', { name: menu, exact: true }).click();
  await page.getByRole('menuitem', { name: action }).first().click();
}

/** Whether that action is possible now: opens the menu, looks and closes it. */
export async function wait(page: Page, action: string, can: boolean, menu = 'Acciones rápidas') {
  await page.getByRole('button', { name: menu, exact: true }).click();
  await expect(page.getByRole('menuitem', { name: action }).first()).toHaveAttribute('aria-disabled', String(!can));
  await page.keyboard.press('Escape');
}
