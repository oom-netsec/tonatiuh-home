// 0.5: «Help» in the account menu opens the screen's page of the docs site for the running version, in the UI's language, and says
// it is online (W9). With a site there is also the doc in the repository, since a fork may have published no site (W8); without a site
// (siteBase missing) Help itself goes to the repository; in a development build, nothing.
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const SITE = 'https://example.invalid/tonatiuh/v0.5.0/';
const menu = async (page: Page) => { await page.getByRole('button', { name: /^Cuenta de|account$/ }).click(); return page.locator('#menu-cuenta'); };
const withSite = (page: Page) => page.route('**/api/v1/settings/about', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), siteBase: SITE } }));

test('development build: no Help, nothing breaks', async ({ page, home, complaints }) => {
  await login(page, home);
  await go(page, home, '/cameras');
  await expect((await menu(page)).getByRole('link', { name: /Ayuda/ })).toHaveCount(0);
  expect(complaints).toEqual([]);
});

test('with the site: the page of the screen, versioned, in the UI language, in another tab', async ({ page, home, complaints }) => {
  await home.sim({ release: true });
  await withSite(page);
  await login(page, home);
  await go(page, home, '/cameras');
  const open = await menu(page), help = open.getByRole('link', { name: /Ayuda/ });
  await expect(help).toHaveAttribute('href', `${SITE}es/usuario.html#5-las-c%C3%A1maras`);
  await expect(help).toHaveAttribute('target', '_blank');
  await expect(help).toHaveAttribute('rel', 'noopener noreferrer');
  await expect(help).toContainText('Ayuda: documentación en línea, necesita internet'); // W9: an offline Pi can't open it, and says so
  const repo = open.getByRole('link', { name: /Documentos en el repositorio/ }); // W8
  await expect(repo).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/es/usuario.md#5-las-c%C3%A1maras');
  await expect(repo).toContainText('necesita internet');
  await expect(repo).toHaveAttribute('target', '_blank');
  await expect(repo).toHaveAttribute('rel', 'noopener noreferrer');
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/settings/users');
  const m = await menu(page);
  await expect(m.getByRole('link', { name: /Help/ })).toHaveAttribute('href', `${SITE}user.html#7-accounts-and-roles`);
  await expect(m.getByRole('link', { name: /Help/ })).toContainText('Help: online docs, needs internet');
  await expect(m.getByRole('link', { name: /Docs in the repository/ })).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/user.md#7-accounts-and-roles');
  // The catalog guides go to the site too.
  await go(page, home, '/devices/connectors/add');
  await expect(page.getByRole('region', { name: "My device isn't listed" }).getByRole('link', { name: /generic guide/i })).toHaveAttribute('href', `${SITE}devices/other.html#anything-else`);
  expect(complaints).toEqual([]);
});

test('without a site (docsBase only): the doc in the repository', async ({ page, home }) => {
  await home.sim({ release: true });
  await login(page, home);
  await go(page, home, '/cameras');
  const m = await menu(page);
  await expect(m.getByRole('link', { name: /Ayuda/ })).toHaveAttribute('href', 'https://example.invalid/tonatiuh/blob/v0.0.0/docs/es/usuario.md#5-las-c%C3%A1maras');
  await expect(m.getByRole('link', { name: /repositorio/ })).toHaveCount(0); // Help already goes there: no second link
});
