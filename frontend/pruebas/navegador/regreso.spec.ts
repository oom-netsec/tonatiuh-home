// 1.20: el regreso de la página del equipo lleva a donde se entró (desde=), con su búsqueda, su filtro y el scroll; directo, a Equipos.
import { entrar, expect, ir, test, uid } from './base';

test('desde Wi-Fi con búsqueda y punto elegido: «Wi-Fi» regresa ahí con todo, también tras recargar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 1280, height: 600 });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: /^AP Centro EJ/ }).click();
  await page.getByPlaceholder(/Nombre, IP, MAC/).fill('iPad');
  await expect(page).toHaveURL(/[?&]q=iPad/);
  await expect(page).toHaveURL(/[?&]ap=AP(\+|%20)Centro/);
  await page.evaluate(() => window.scrollTo(0, 400));
  const y = await page.evaluate(() => scrollY);
  await page.locator('tbody tr', { hasText: 'iPad' }).getByRole('link', { name: 'iPad', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/equipos/${uid(24)}\\?desde=`));
  const vuelta = page.getByRole('link', { name: '← Wi-Fi' });
  await expect(vuelta).toBeVisible();
  await page.reload();
  await expect(vuelta).toBeVisible();
  await vuelta.click();
  await expect(page).toHaveURL(/\/red\/wifi\?/);
  await expect(page.getByPlaceholder(/Nombre, IP, MAC/)).toHaveValue('iPad');
  await expect(page.getByRole('button', { name: /^AP Centro EJ/ })).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(y - 50);
});

test('desde Salud dice «Salud»; directo, «Equipos»; una dirección de fuera no se sigue', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.locator('ul.hall').getByRole('link', { name: 'Consola' }).click();
  await expect(page.getByRole('link', { name: '← Salud' })).toHaveAttribute('href', '/operacion');
  await ir(page, casa, `/equipos/${uid(13)}`);
  await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/equipos');
  await ir(page, casa, `/equipos/${uid(13)}?desde=${encodeURIComponent('//ejemplo.invalid/x')}`);
  await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/equipos');
});

for (const d of ['/%09/ejemplo.invalid/x', '/%0a/ejemplo.invalid/x', '/%0d/ejemplo.invalid/x', '%2F%2Fejemplo.invalid', '%2F%5Cejemplo.invalid', 'https%3A%2F%2Fejemplo.invalid', 'javascript%3Aalert(1)', '%2Fno%2Fexiste'])
  test(`desde=${d} no se sigue: regresa a Equipos`, async ({ page, casa }) => {
    await casa.sim({ silencio: true });
    await entrar(page, casa);
    await page.goto(`${casa.base}/equipos/${uid(13)}?desde=${d}`);
    await expect(page.getByRole('link', { name: '← Equipos' })).toHaveAttribute('href', '/equipos');
  });

test('de equipo en equipo, el regreso es al origen primero', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(13)}?desde=${encodeURIComponent('/red/wifi')}`);
  await page.evaluate((id) => { const a = document.createElement('a'); a.href = `/equipos/${id}`; a.textContent = 'otro'; a.id = 'otro'; document.querySelector('main')!.append(a); }, uid(12));
  await page.locator('#otro').click();
  await expect(page).toHaveURL(new RegExp(`/equipos/${uid(12)}\\?desde=%2Fred%2Fwifi$`));
  await expect(page.getByRole('link', { name: '← Wi-Fi' })).toBeVisible();
});
