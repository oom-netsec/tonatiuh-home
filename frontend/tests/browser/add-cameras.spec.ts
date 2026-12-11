// Alta de cámaras ONVIF y RTSP: descubrir, probar y dar de alta. La contraseña de la prueba no se guarda ni se muestra de vuelta.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

const hears = (page: Page) => {
  const bodies: Record<string, any>[] = [];
  page.on('request', (r) => { const u = new URL(r.url()); if (r.method() === 'POST' && u.pathname.startsWith('/api/')) bodies.push({ ...(r.postData() ? r.postDataJSON() : {}), a: u.pathname.slice(7) }); });
  return bodies;
};

test('ONVIF: se descubre, se prueba (la contraseña no vuelve), se elige perfil y se da de alta', async ({ page, home }) => {
  await home.sim({ silence: true });
  const bodies = hears(page);
  await login(page, home);
  await go(page, home, '/devices/new');
  const network = page.getByRole('region', { name: 'Cámaras en la red' });
  // Lo último que se descubrió: una nueva y una que ya es equipo.
  await expect(network.locator('li')).toHaveCount(2);
  await expect(network.locator('li', { hasText: 'Cámara Entrada' }).getByRole('link', { name: 'Ya está en el inventario' })).toHaveAttribute('href', `/devices/${uid(14)}`);
  await network.getByRole('button', { name: 'Buscar cámaras' }).click();
  await expect.poll(() => bodies.filter((c) => c.a === '/cameras/discover').length).toBe(1);
  await network.getByRole('button', { name: 'Buscar cámaras' }).click();
  await expect(network.getByRole('status')).toHaveText('Ya se preguntó hace menos de un minuto: espera un poco');
  await network.locator('li', { hasText: 'Camara patio' }).getByRole('button', { name: 'Usar' }).click();
  await page.getByRole('button', { name: 'Seguir', exact: true }).click();

  await expect(page.getByLabel('Nombre')).toHaveValue('Camara patio');
  await expect(page.getByLabel('Modelo')).toHaveValue('IPC-EJEMPLO');
  const video = page.locator('select:has(option[value="tapo"])');
  await expect(video.locator('option:checked')).toHaveText('Cámara ONVIF');
  await expect(page.getByLabel('Puerto ONVIF')).toHaveValue('80');
  const test = page.getByRole('group', { name: 'Probar antes de dar de alta' });
  await expect(test.getByLabel('IP de la cámara')).toHaveValue('192.0.2.40');
  await test.getByLabel('Usuario').fill('admin');
  await test.getByLabel('Contraseña').fill('bad');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('La cámara no aceptó el usuario o la contraseña');
  await expect(test.getByLabel('Contraseña')).toHaveValue(''); // no se queda
  await test.getByLabel('Contraseña').fill('secreta-1');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('Hay video');
  await expect(test).toContainText('Ejemplo IPC-EJEMPLO, V1.0.0');
  await expect(test).not.toContainText('sin cifrar');
  await expect(test.getByLabel('Contraseña')).toHaveValue('');
  expect(await page.content()).not.toContain('secreta-1');
  expect(bodies.filter((c) => c.a === '/cameras/test').at(-1)).toMatchObject({ ip: '192.0.2.40', type: 'onvif', port: 80, user: 'admin', password: 'secreta-1' });
  const profiles = test.getByRole('radiogroup', { name: 'Perfil' });
  await expect(profiles.getByRole('radio', { name: /Secundario, 640 × 360, H264/ })).toBeChecked(); // el que usaría: el de menor resolución
  await profiles.getByRole('radio', { name: /Principal/ }).check();
  for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Seguir', exact: true }).click();
  await expect(page.locator('.checks')).toContainText('Cámara ONVIF');
  await page.getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page).toHaveURL(/\/devices\/[0-9a-f-]{36}$/);
  const enroll = bodies.find((c) => c.a === '/devices')!;
  expect(enroll.streams).toEqual([{ type: 'onvif', channel: null, secret: 'missing', port: 80, profile: 'perfil_1' }]);
  expect(JSON.stringify(enroll)).not.toContain('secreta-1');
});

test('RTSP a mano: la ruta empieza con /, la IP debe ser de la casa, y sin puerto no se manda', async ({ page, home }) => {
  await home.sim({ silence: true });
  const bodies = hears(page);
  await login(page, home);
  await go(page, home, '/devices/new');
  await page.getByRole('button', { name: 'Seguir sin MAC' }).click();
  await page.getByLabel('Nombre').fill('Cámara bodega');
  await page.getByLabel('Tipo').selectOption('camera');
  await page.locator('select:has(option[value="tapo"])').selectOption('rtsp');
  const path = page.getByLabel('Ruta RTSP');
  await path.fill('stream1');
  await expect(page.getByRole('alert')).toContainText('empieza con /');
  await expect(page.getByRole('button', { name: 'Seguir', exact: true })).toBeDisabled();
  await path.fill('/stream1');
  await expect(page.getByRole('button', { name: 'Seguir', exact: true })).toBeEnabled();
  const test = page.getByRole('group', { name: 'Probar antes de dar de alta' });
  await test.getByLabel('IP de la cámara').fill('203.0.113.9');
  await test.getByLabel('Usuario').fill('admin');
  await test.getByLabel('Contraseña').fill('x');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('203.0.113.9 no es una dirección de la casa');
  await test.getByLabel('IP de la cámara').fill('192.0.2.77');
  await test.getByLabel('Contraseña').fill('x');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('Hay video');
  await expect(test.getByRole('radiogroup')).toHaveCount(0); // RTSP no tiene perfiles
  await expect(test).toContainText('pidió usuario y contraseña sin cifrar'); // basica: el simulador la pide en RTSP
  expect(bodies.filter((c) => c.a === '/cameras/test').at(-1)).toMatchObject({ ip: '192.0.2.77', type: 'rtsp', path: '/stream1', port: null });
  for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Seguir', exact: true }).click();
  await page.getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page).toHaveURL(/\/devices\/[0-9a-f-]{36}$/);
  expect(bodies.find((c) => c.a === '/devices')!.streams).toEqual([{ type: 'rtsp', channel: null, secret: 'missing', path: '/stream1' }]);
});

for (const language of ['es', 'en']) test(`${language}: cámaras en la red y la prueba caben en 360 px y pasan AA`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await login(page, home, 'admin', { language });
  await go(page, home, '/devices/new');
  await page.locator('li', { hasText: 'Camara patio' }).getByRole('button').first().click();
  await page.getByRole('button', { name: language === 'es' ? 'Seguir' : 'Continue', exact: true }).click();
  await page.locator('fieldset.test').waitFor();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});

test('descubrir no configurado (503): se dice en lugar de la lista, y el alta sigue', async ({ page, home }) => {
  await home.sim({ silence: true, fail: { discoveredCameras: [503, 'unavailable', 'Descubrir cámaras no está configurado en esta instalación'] } });
  await login(page, home);
  await go(page, home, '/devices/new');
  await expect(page.getByRole('region', { name: 'Cámaras en la red' })).toContainText('Descubrir cámaras no está configurado en esta instalación');
  await expect(page.getByRole('button', { name: 'Seguir sin MAC' })).toBeEnabled();
});

test('Tapo y Dahua también se prueban antes de dar de alta: el mismo stream que tendrán, Dahua con su primer canal (audit 0.4 D4)', async ({ page, home }) => {
  await home.sim({ silence: true });
  const bodies = hears(page);
  await login(page, home);
  await go(page, home, '/devices/new?video=dahua&model=Dahua');
  await page.getByRole('button', { name: 'Quién es' }).click();
  await page.getByLabel('Canales').fill('3-4, 6');
  const test = page.getByRole('group', { name: 'Probar antes de dar de alta' });
  await test.getByLabel('IP de la cámara').fill('192.0.2.41');
  await test.getByLabel('Usuario').fill('visor');
  await test.getByLabel('Contraseña').fill('secreta-2');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('Hay video');
  await expect(test.getByRole('radiogroup')).toHaveCount(0); // profiles are ONVIF's
  expect(bodies.filter((c) => c.a === '/cameras/test').at(-1)).toMatchObject({ ip: '192.0.2.41', type: 'dahua', channel: 3, port: null, path: null, profile: null, user: 'visor' });
  await page.locator('select:has(option[value="tapo"])').selectOption('tapo');
  await test.getByLabel('Usuario').fill('cuenta-tapo');
  await test.getByLabel('Contraseña').fill('secreta-3');
  await test.getByRole('button', { name: 'Probar' }).click();
  await expect(test.getByRole('status')).toContainText('Hay video');
  expect(bodies.filter((c) => c.a === '/cameras/test').at(-1)).toMatchObject({ ip: '192.0.2.41', type: 'tapo', channel: null, user: 'cuenta-tapo' });
});
