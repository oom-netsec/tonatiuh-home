// Varios switches (contrato 1.12): con uno solo nada cambia; con otro elegido, todo lo del switch lleva ?switch=.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, mandar, test } from './base';

/** Lo que pide la página a la API: ruta con su consulta, y los cuerpos de lo que manda. */
const oye = (page: Page) => {
  const pedidos: string[] = [], cuerpos: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (!u.pathname.startsWith('/api/')) return;
    pedidos.push(decodeURIComponent(u.pathname.slice(7) + u.search));
    if (r.method() === 'POST' && r.postData()) cuerpos.push({ ruta: u.pathname.slice(7) + u.search, ...r.postDataJSON() });
  });
  return { pedidos, cuerpos };
};
const conPin = async (page: Page, boton: RegExp) => {
  const d = page.getByRole('dialog');
  if (await d.getByText('Entiendo lo que se cae').count()) await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: boton }).click();
  return d;
};

test('un solo switch: las pantallas del switch quedan idénticas a las de 1.11 y nada pide ?switch=', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const { pedidos, cuerpos } = oye(page);
  await entrar(page, casa);
  for (const [ruta, nombre] of [['/red/switch', 'switch'], ['/red/switch?puerto=Gi0/9', 'puerto'], ['/red/switch/plantilla?puerto=Gi0%2F16&plantilla=pc', 'plantilla'], ['/red/programados?puerto=Gi0/10', 'programados']] as const) {
    await ir(page, casa, ruta);
    await expect(page.locator('main [aria-busy="true"]')).toHaveCount(0);
    await expect(page.locator('main .esqueleto')).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Switches' })).toHaveCount(0);
    await expect(page.locator('main'), ruta).toMatchAriaSnapshot({ name: `un-switch-${nombre}.aria.yml` });
  }
  expect(pedidos.some((p) => p.startsWith('/red/switches'))).toBe(true); // sí pregunta cuántos hay
  expect(pedidos.filter((p) => /[?&]switch=/.test(p))).toEqual([]);
  expect(cuerpos.filter((c) => 'switch' in c)).toEqual([]);
});

test('dos switches: se elige arriba; puertos con su nombre del switch y todo lo de un puerto lleva ?switch=', async ({ page, casa }) => {
  await casa.sim({ silencio: true, switches: true });
  const { pedidos, cuerpos } = oye(page);
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const nav = page.getByRole('navigation', { name: 'Switches' });
  await expect(nav.getByRole('link')).toHaveText(['Switch', 'sotano']);
  await expect(nav.getByRole('link', { name: 'Switch' })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('button', { name: 'Gi0/9', exact: true })).toBeVisible();
  await nav.getByRole('link', { name: 'sotano' }).click();
  await expect(page).toHaveURL(/\/red\/switch\?switch=sotano$/);
  await expect(nav.getByRole('link', { name: 'sotano' })).toHaveAttribute('aria-current', 'page');
  // Nombres libres, en el orden del switch; nada de Gi del principal.
  await expect(page.locator('tbody td.principal')).toHaveText(['Fa0/1', 'Fa0/2', 'Te1/1/1', 'Po1']);
  await expect(page.getByRole('button', { name: 'Gi0/9', exact: true })).toHaveCount(0);
  expect(pedidos).toContain('/red/switch?switch=sotano');
  expect(pedidos).toContain('/acciones?switch=sotano');

  await page.getByRole('button', { name: 'Fa0/2', exact: true }).click();
  await expect.poll(() => pedidos.some((p) => p.startsWith('/red/switch/puertos/Fa0/2?') && p.includes('switch=sotano'))).toBe(true);
  await expect.poll(() => pedidos).toContain('/red/switch/puertos/Fa0/2/plantillas?switch=sotano');
  await mandar(page, 'Acciones rápidas', 'Apagar');
  const d = await conPin(page, /^Apagar/);
  await expect(d).toHaveCount(0);
  expect(cuerpos.at(-1)).toMatchObject({ ruta: '/acciones', accion: 'apagar', puerto: 'Fa0/2', switch: 'sotano' });
  await expect(page.locator('.curso')).toContainText('Fa0/2');

  // Planes de puerto: por ahora solo en el principal (409 solo_acciones). Se dice en el menú y en la plantilla, y no se simula.
  const SOLO = 'En «sotano» por ahora no hay planes de puerto: solo en el principal';
  await page.getByRole('button', { name: 'Configs', exact: true }).click();
  const pc = page.getByRole('menuitem', { name: /Para PC/ });
  await expect(pc).toHaveAttribute('aria-disabled', 'true');
  await expect(pc).toContainText(SOLO);
  await page.keyboard.press('Escape');
  await ir(page, casa, '/red/switch/plantilla?puerto=Fa0%2F2&plantilla=pc&switch=sotano');
  await expect(page.getByRole('main')).toContainText(SOLO);
  await expect(page.getByRole('link', { name: 'Fa0/2' })).toHaveAttribute('href', '/red/switch?puerto=Fa0%2F2&switch=sotano');
  await page.waitForTimeout(500); // el simulacro se pide a los 350 ms: no debe salir
  expect(pedidos.filter((p) => p.includes('/simulacro'))).toEqual([]);

  // Programar: llega con el switch, sus puertos, simula y manda con él.
  await ir(page, casa, '/red/switch?puerto=Fa0/1&switch=sotano');
  await mandar(page, 'Configs', 'Programar…');
  await expect(page).toHaveURL(/\/red\/programados\?puerto=Fa0%2F1&switch=sotano$/);
  const f = page.getByRole('form', { name: 'Programar' });
  await expect(f.getByLabel('Puerto')).toHaveValue('Fa0/1');
  await expect(f.getByLabel('Puerto').locator('option')).toHaveText(['—', /^Fa0\/1/, /^Fa0\/2/, /^Te1\/1\/1/, /^Po1/]);
  await f.getByLabel('Qué hace').selectOption('bounce');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status')).toContainText(/Le toca:/);
  expect(pedidos.filter((p) => p.startsWith('/programadas/simular')).every((p) => p.includes('switch=sotano'))).toBe(true);
  await f.getByRole('button', { name: 'Programar' }).click();
  await conPin(page, /^Programar/);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(cuerpos.at(-1)).toMatchObject({ ruta: '/programadas', accion: 'bounce', puerto: 'Fa0/1', switch: 'sotano' });
  await expect(page.locator('li', { hasText: /Reiniciar enlace en sotano Fa0\/1/ })).toBeVisible();
});

test('dos switches: el tráfico de otro no se pinta en este, y una clave que no existe lo dice', async ({ page, casa }) => {
  await casa.sim({ silencio: true, switches: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const celda = (puerto: string) => page.locator('tbody tr', { hasText: puerto }).locator('td').nth(4);
  const antes = await celda('Gi0/9').textContent();
  const t = (sw: string | undefined, puerto: string, entradaBps: number) => casa.sim({ evento: 'trafico', datos: { cuando: new Date().toISOString(), ...(sw ? { switch: sw } : {}), puertos: [{ puerto, entradaBps, salidaBps: 1 }] } });
  await t('sotano', 'Gi0/9', 987e6);
  await t(undefined, 'Gi0/8', 7e6); // llega después: si este ya se pintó, el otro ya pasó
  await expect(celda('Gi0/8')).toHaveText('7.0 Mb/s');
  await expect(celda('Gi0/9')).toHaveText(antes!);
  await page.getByRole('navigation', { name: 'Switches' }).getByRole('link', { name: 'sotano' }).click();
  await t('sotano', 'Fa0/1', 5e6);
  await expect(celda('Fa0/1')).toHaveText('5.0 Mb/s');
  await ir(page, casa, '/red/switch?switch=nada');
  await expect(page.getByRole('main')).toContainText('No hay un switch «nada»');
});

test('switch que solo se lee: se dice arriba, no se guarda ni se manda nada; su respaldo sale con su nombre', async ({ page, casa }) => {
  await casa.sim({ silencio: true, switches: true, sotanoLee: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?switch=sotano');
  const LEE = 'Este switch solo se lee: el ejecutor no lo tiene configurado para escribir';
  await expect(page.getByRole('main')).toContainText(LEE);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await page.getByRole('button', { name: 'Fa0/1', exact: true }).click();
  await page.getByRole('button', { name: 'Acciones rápidas', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toContainText(LEE);
  await page.keyboard.press('Escape');
  // El principal sigue como siempre.
  await ir(page, casa, '/red/switch');
  await expect(page.getByRole('main')).not.toContainText(LEE);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeEnabled();
  // Respaldos: el otro switch con su nombre; comparar puertos solo en el principal (sus puertos son otros).
  await ir(page, casa, '/operacion/respaldos');
  const otro = page.locator('section').filter({ has: page.getByRole('heading', { name: 'Switch sotano' }) }).last();
  await expect(otro).toBeVisible();
  await expect(otro.getByRole('button', { name: 'Comparar puertos' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Comparar puertos' })).toHaveCount(1);
});

test('switch sin tabla CDP: no se sabe cuál es el enlace y no se le escribe; se dice arriba', async ({ page, casa }) => {
  await casa.sim({ silencio: true, switches: true, sotanoSinCdp: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?switch=sotano');
  const CDP = 'No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch';
  await expect(page.getByRole('main')).toContainText(CDP);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await page.getByRole('button', { name: 'Fa0/1', exact: true }).click();
  await page.getByRole('button', { name: 'Acciones rápidas', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toContainText(CDP);
});
