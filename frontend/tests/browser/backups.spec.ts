// Comparing configuration when the backup port belongs to another app (2026-11-30, owner's photo on iPad).
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const TEXT = 'Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados.';
const failure = { status: 503, json: { code: 'no_tftp', message: TEXT, requestId: '-' } }; // contract 1.5: it already arrives readable for people
const live = (u: string) => /[?&](a|b)=(now|start)/.test(u);
/** The switch cannot be read; what is saved can. */
const noPort = async (page: Page) => {
  await page.route('**/api/v1/backups/switch/compare?*', (r) => (live(r.request().url()) ? r.fulfill(failure) : r.fallback()));
  await page.route('**/api/v1/backups/switch', (r) => (r.request().method() === 'POST' ? r.fulfill(failure) : r.fallback()));
};
const known = (page: Page) => page.route('**/api/v1/backups', async (r) => r.fulfill({ json: (await (await r.fetch()).json()).map((x: any) => (x.device === 'switch' ? { ...x, live: false, liveUnavailable: TEXT } : x)) }));
const sw = (page: Page) => page.locator('section', { has: page.getByLabel('Primera configuración') }).first();

async function closed(page: Page) {
  const s = sw(page);
  await expect(s.getByText(TEXT)).toBeVisible();
  await expect(page.getByText('El puerto 69')).toHaveCount(0);
  const take = s.getByRole('button', { name: 'Tomar respaldo' });
  await expect(take).toBeDisabled();
  await expect(take).toHaveAccessibleDescription(TEXT);
  for (const l of ['Primera configuración', 'Segunda configuración']) for (const v of ['now', 'start']) await expect(s.getByLabel(l).locator(`option[value=${v}]`)).toBeDisabled();
  for (const l of ['Primera configuración', 'Segunda configuración']) expect(['now', 'start']).not.toContain(await s.getByLabel(l).inputValue());
}

test('si ya se sabe (`enVivo`), no deja tocar y fallar: motivo al lado, y lo guardado se compara', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await noPort(page);
  await known(page);
  const requests: string[] = [];
  page.on('request', (r) => { if (/\/backups\/switch(\/compare\?|$)/.test(r.url()) && (r.method() === 'POST' || live(r.url()))) requests.push(r.url()); });
  await go(page, home, '/operations/backups');
  await closed(page);
  await page.getByRole('button', { name: 'Comparar', exact: true }).first().click();
  await expect(page.getByRole('region', { name: /contra/ })).toBeVisible();
  expect(requests).toEqual([]);
});

test('si se entera por el error, lo dice para personas, sin aviso flotante, y cierra lo que no sirve', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await noPort(page);
  await go(page, home, '/operations/backups');
  await sw(page).getByRole('button', { name: 'Tomar respaldo' }).click();
  await closed(page);
  await expect(page.locator('.notices .warning')).toHaveCount(0);
});

test('una dirección compartida con «ahora» tampoco enseña el texto técnico', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await noPort(page);
  await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=now');
  await sw(page).getByRole('button', { name: 'Comparar', exact: true }).click(); // audit: opening the link does not read the switch; you compare by hand
  await closed(page);
});

test('otro error se dice junto a su equipo, no encima de los botones (iPad)', async ({ page, home }) => {
  await page.setViewportSize({ width: 834, height: 1194 });
  await home.sim({ silence: true });
  await login(page, home);
  await page.route('**/api/v1/backups/switch/compare?*', (r) => r.fulfill({ status: 409, json: { code: 'busy', message: 'Hay otra copia en curso', requestId: '-' } }));
  await go(page, home, '/operations/backups');
  await sw(page).getByRole('button', { name: 'Comparar', exact: true }).click();
  await expect(sw(page).getByText('Hay otra copia en curso')).toBeVisible();
  await expect(page.locator('.notices .warning')).toHaveCount(0);
  await expect(sw(page).getByRole('button', { name: 'Tomar respaldo' })).toBeEnabled();
});

test('en iPad un aviso flotante deja libres los botones de la fila', async ({ page, home }) => {
  await page.setViewportSize({ width: 834, height: 1194 });
  await home.sim({ silence: true, taskLasts: 3000 });
  await login(page, home);
  await go(page, home, '/operations/backups');
  await sw(page).getByRole('button', { name: 'Tomar respaldo' }).click();
  const warning = (await page.locator('.progress [data-row]').first().boundingBox())!;
  const covers = await page.locator('tbody .buttons .button').evaluateAll((l, a) => l.map((e) => e.getBoundingClientRect()).filter((b) => a.x < b.right && a.x + a.width > b.left).length, warning);
  expect(covers).toBe(0);
});

test('lo elegido en las listas es lo que se compara', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/backups');
  const s = sw(page), ops = await s.getByLabel('Segunda configuración').locator('option').evaluateAll((l) => l.map((or) => (or as HTMLOptionElement).value).filter((v) => !['now', 'start'].includes(v)));
  await s.getByLabel('Primera configuración').selectOption(ops[0]!);
  await s.getByLabel('Segunda configuración').selectOption(ops[1]!);
  const asks = page.waitForRequest((r) => r.url().includes('/backups/switch/compare?'));
  await s.getByRole('button', { name: 'Comparar', exact: true }).click();
  const q = new URL((await asks).url()).searchParams;
  expect([q.get('a'), q.get('b')]).toEqual([ops[0], ops[1]]);
});

test('presencia: «Cuenta para la presencia»', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/devices');
  await page.locator('tbody a', { hasText: 'iPad' }).first().click();
  await page.getByRole('button', { name: 'Editar' }).click();
  await expect(page.getByRole('dialog').getByLabel('Cuenta para la presencia')).toBeVisible();
});
