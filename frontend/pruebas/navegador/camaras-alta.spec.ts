// Alta de cámaras ONVIF y RTSP (contrato 1.13): descubrir, probar y dar de alta. La contraseña de la prueba no se guarda ni se muestra de vuelta.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

const oye = (page: Page) => {
  const cuerpos: Record<string, any>[] = [];
  page.on('request', (r) => { const u = new URL(r.url()); if (r.method() === 'POST' && u.pathname.startsWith('/api/')) cuerpos.push({ ...(r.postData() ? r.postDataJSON() : {}), a: u.pathname.slice(7) }); });
  return cuerpos;
};

test('ONVIF: se descubre, se prueba (la contraseña no vuelve), se elige perfil y se da de alta', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const cuerpos = oye(page);
  await entrar(page, casa);
  await ir(page, casa, '/equipos/alta');
  const red = page.getByRole('region', { name: 'Cámaras en la red' });
  // Lo último que se descubrió: una nueva y una que ya es equipo.
  await expect(red.locator('li')).toHaveCount(2);
  await expect(red.locator('li', { hasText: 'Cámara Entrada' }).getByRole('link', { name: 'Ya está en el inventario' })).toHaveAttribute('href', `/equipos/${uid(14)}`);
  await red.getByRole('button', { name: 'Buscar cámaras' }).click();
  await expect.poll(() => cuerpos.filter((c) => c.a === '/camaras/descubrir').length).toBe(1);
  await red.getByRole('button', { name: 'Buscar cámaras' }).click();
  await expect(red.getByRole('status')).toHaveText('Ya se preguntó hace menos de un minuto: espera un poco');
  await red.locator('li', { hasText: 'Camara patio' }).getByRole('button', { name: 'Usar' }).click();
  await page.getByRole('button', { name: 'Seguir', exact: true }).click();

  await expect(page.getByLabel('Nombre')).toHaveValue('Camara patio');
  await expect(page.getByLabel('Modelo')).toHaveValue('IPC-EJEMPLO');
  const video = page.locator('select:has(option[value="tapo"])');
  await expect(video.locator('option:checked')).toHaveText('Cámara ONVIF');
  await expect(page.getByLabel('Puerto ONVIF')).toHaveValue('80');
  const prueba = page.getByRole('group', { name: 'Probar antes de dar de alta' });
  await expect(prueba.getByLabel('IP de la cámara')).toHaveValue('192.0.2.40');
  await prueba.getByLabel('Usuario').fill('admin');
  await prueba.getByLabel('Contraseña').fill('mala');
  await prueba.getByRole('button', { name: 'Probar' }).click();
  await expect(prueba.getByRole('status')).toContainText('La cámara no aceptó el usuario o la contraseña');
  await expect(prueba.getByLabel('Contraseña')).toHaveValue(''); // no se queda
  await prueba.getByLabel('Contraseña').fill('secreta-1');
  await prueba.getByRole('button', { name: 'Probar' }).click();
  await expect(prueba.getByRole('status')).toContainText('Hay video');
  await expect(prueba).toContainText('Ejemplo IPC-EJEMPLO, V1.0.0');
  await expect(prueba).not.toContainText('sin cifrar');
  await expect(prueba.getByLabel('Contraseña')).toHaveValue('');
  expect(await page.content()).not.toContain('secreta-1');
  expect(cuerpos.filter((c) => c.a === '/camaras/probar').at(-1)).toMatchObject({ ip: '192.0.2.40', tipo: 'onvif', puerto: 80, usuario: 'admin', contrasena: 'secreta-1' });
  const perfiles = prueba.getByRole('radiogroup', { name: 'Perfil' });
  await expect(perfiles.getByRole('radio', { name: /Secundario, 640 × 360, H264/ })).toBeChecked(); // el que usaría: el de menor resolución
  await perfiles.getByRole('radio', { name: /Principal/ }).check();
  for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Seguir', exact: true }).click();
  await expect(page.locator('.revisa')).toContainText('Cámara ONVIF');
  await page.getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page).toHaveURL(/\/equipos\/[0-9a-f-]{36}$/);
  const alta = cuerpos.find((c) => c.a === '/equipos')!;
  expect(alta.flujos).toEqual([{ tipo: 'onvif', canal: null, secreto: 'falta', puerto: 80, perfil: 'perfil_1' }]);
  expect(JSON.stringify(alta)).not.toContain('secreta-1');
});

test('RTSP a mano: la ruta empieza con /, la IP debe ser de la casa, y sin puerto no se manda', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const cuerpos = oye(page);
  await entrar(page, casa);
  await ir(page, casa, '/equipos/alta');
  await page.getByRole('button', { name: 'Seguir sin MAC' }).click();
  await page.getByLabel('Nombre').fill('Cámara bodega');
  await page.getByLabel('Tipo').selectOption('camara');
  await page.locator('select:has(option[value="tapo"])').selectOption('rtsp');
  const ruta = page.getByLabel('Ruta RTSP');
  await ruta.fill('stream1');
  await expect(page.getByRole('alert')).toContainText('empieza con /');
  await expect(page.getByRole('button', { name: 'Seguir', exact: true })).toBeDisabled();
  await ruta.fill('/stream1');
  await expect(page.getByRole('button', { name: 'Seguir', exact: true })).toBeEnabled();
  const prueba = page.getByRole('group', { name: 'Probar antes de dar de alta' });
  await prueba.getByLabel('IP de la cámara').fill('203.0.113.9');
  await prueba.getByLabel('Usuario').fill('admin');
  await prueba.getByLabel('Contraseña').fill('x');
  await prueba.getByRole('button', { name: 'Probar' }).click();
  await expect(prueba.getByRole('status')).toContainText('203.0.113.9 no es una dirección de la casa');
  await prueba.getByLabel('IP de la cámara').fill('192.0.2.77');
  await prueba.getByLabel('Contraseña').fill('x');
  await prueba.getByRole('button', { name: 'Probar' }).click();
  await expect(prueba.getByRole('status')).toContainText('Hay video');
  await expect(prueba.getByRole('radiogroup')).toHaveCount(0); // RTSP no tiene perfiles
  await expect(prueba).toContainText('pidió usuario y contraseña sin cifrar'); // basica: el simulador la pide en RTSP
  expect(cuerpos.filter((c) => c.a === '/camaras/probar').at(-1)).toMatchObject({ ip: '192.0.2.77', tipo: 'rtsp', ruta: '/stream1', puerto: null });
  for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Seguir', exact: true }).click();
  await page.getByRole('button', { name: 'Dar de alta' }).click();
  await expect(page).toHaveURL(/\/equipos\/[0-9a-f-]{36}$/);
  expect(cuerpos.find((c) => c.a === '/equipos')!.flujos).toEqual([{ tipo: 'rtsp', canal: null, secreto: 'falta', ruta: '/stream1' }]);
});

for (const idioma of ['es', 'en']) test(`${idioma}: cámaras en la red y la prueba caben en 360 px y pasan AA`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/equipos/alta');
  await page.locator('li', { hasText: 'Camara patio' }).getByRole('button').first().click();
  await page.getByRole('button', { name: idioma === 'es' ? 'Seguir' : 'Continue', exact: true }).click();
  await page.locator('fieldset.prueba').waitFor();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});

test('descubrir no configurado (503): se dice en lugar de la lista, y el alta sigue', async ({ page, casa }) => {
  await casa.sim({ silencio: true, fallar: { camarasDescubiertas: [503, 'no_disponible', 'Descubrir cámaras no está configurado en esta instalación'] } });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/alta');
  await expect(page.getByRole('region', { name: 'Cámaras en la red' })).toContainText('Descubrir cámaras no está configurado en esta instalación');
  await expect(page.getByRole('button', { name: 'Seguir sin MAC' })).toBeEnabled();
});
