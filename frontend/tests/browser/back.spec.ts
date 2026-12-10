// 1.20: el regreso de la página del equipo lleva a donde se entró (desde=), con su búsqueda, su filtro y el scroll; directo, a Equipos.
import { login, expect, go, test, uid } from './base';

test('desde Wi-Fi con búsqueda y punto elegido: «Wi-Fi» regresa ahí con todo, también tras recargar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 1280, height: 600 });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await page.getByRole('button', { name: /^AP Centro EJ/ }).click();
  await page.getByPlaceholder(/Nombre, IP, MAC/).fill('iPad');
  await expect(page).toHaveURL(/[?&]q=iPad/);
  await expect(page).toHaveURL(/[?&]ap=AP(\+|%20)Centro/);
  await page.evaluate(() => window.scrollTo(0, 400));
  const y = await page.evaluate(() => scrollY);
  await page.locator('tbody tr', { hasText: 'iPad' }).getByRole('link', { name: 'iPad', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/devices/${uid(24)}\\?since=`));
  const round = page.getByRole('link', { name: '← Wi-Fi' });
  await expect(round).toBeVisible();
  await page.reload();
  await expect(round).toBeVisible();
  await round.click();
  await expect(page).toHaveURL(/\/network\/wifi\?/);
  await expect(page.getByPlaceholder(/Nombre, IP, MAC/)).toHaveValue('iPad');
  await expect(page.getByRole('button', { name: /^AP Centro EJ/ })).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(y - 50);
});

test('desde Salud dice «Salud»; directo, «Equipos»; una dirección de fuera no se sigue', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.locator('ul.hall').getByRole('link', { name: 'Consola' }).click();
  await expect(page.getByRole('link', { name: '← Salud' })).toHaveAttribute('href', '/operations');
  await go(page, home, `/devices/${uid(13)}`);
  await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/devices');
  await go(page, home, `/devices/${uid(13)}?since=${encodeURIComponent('//ejemplo.invalid/x')}`);
  await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/devices');
});

for (const d of ['/%09/ejemplo.invalid/x', '/%0a/ejemplo.invalid/x', '/%0d/ejemplo.invalid/x', '%2F%2Fejemplo.invalid', '%2F%5Cejemplo.invalid', 'https%3A%2F%2Fejemplo.invalid', 'javascript%3Aalert(1)', '%2Fno%2Fexiste'])
  test(`desde=${d} no se sigue: regresa a Equipos`, async ({ page, home }) => {
    await home.sim({ silence: true });
    await login(page, home);
    await page.goto(`${home.base}/devices/${uid(13)}?since=${d}`);
    await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/devices');
  });

test('de equipo en equipo, el regreso es al origen primero', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${uid(13)}?since=${encodeURIComponent('/network/wifi')}`);
  await page.evaluate((id) => { const a = document.createElement('a'); a.href = `/devices/${id}`; a.textContent = 'other'; a.id = 'other'; document.querySelector('main')!.append(a); }, uid(12));
  await page.locator('#other').click();
  await expect(page).toHaveURL(new RegExp(`/devices/${uid(12)}\\?since=%2Fnetwork%2Fwifi$`));
  await expect(page.getByRole('link', { name: '← Wi-Fi' })).toBeVisible();
});
