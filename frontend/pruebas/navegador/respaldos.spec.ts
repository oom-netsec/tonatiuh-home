// Comparar configuración cuando el puerto de copias es de otra app (2026-11-30, foto del dueño en iPad).
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test } from './base';

const TEXTO = 'Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados.';
const falla = { status: 503, json: { codigo: 'sin_tftp', mensaje: TEXTO, idPeticion: '-' } }; // contrato 1.5: ya llega para personas
const enVivo = (u: string) => /[?&](a|b)=(ahora|arranque)/.test(u);
/** El switch no puede leerse; lo guardado sí. */
const sinPuerto = async (page: Page) => {
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => (enVivo(r.request().url()) ? r.fulfill(falla) : r.fallback()));
  await page.route('**/api/v1/respaldos/switch', (r) => (r.request().method() === 'POST' ? r.fulfill(falla) : r.fallback()));
};
const sabido = (page: Page) => page.route('**/api/v1/respaldos', async (r) => r.fulfill({ json: (await (await r.fetch()).json()).map((x: any) => (x.equipo === 'switch' ? { ...x, enVivo: false, enVivoNo: TEXTO } : x)) }));
const sw = (page: Page) => page.locator('section', { has: page.getByLabel('Primera configuración') }).first();

async function cerrado(page: Page) {
  const s = sw(page);
  await expect(s.getByText(TEXTO)).toBeVisible();
  await expect(page.getByText('El puerto 69')).toHaveCount(0);
  const tomar = s.getByRole('button', { name: 'Tomar respaldo' });
  await expect(tomar).toBeDisabled();
  await expect(tomar).toHaveAccessibleDescription(TEXTO);
  for (const l of ['Primera configuración', 'Segunda configuración']) for (const v of ['ahora', 'arranque']) await expect(s.getByLabel(l).locator(`option[value=${v}]`)).toBeDisabled();
  for (const l of ['Primera configuración', 'Segunda configuración']) expect(['ahora', 'arranque']).not.toContain(await s.getByLabel(l).inputValue());
}

test('si ya se sabe (`enVivo`), no deja tocar y fallar: motivo al lado, y lo guardado se compara', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await sinPuerto(page);
  await sabido(page);
  const pedidos: string[] = [];
  page.on('request', (r) => { if (/\/respaldos\/switch(\/comparar\?|$)/.test(r.url()) && (r.method() === 'POST' || enVivo(r.url()))) pedidos.push(r.url()); });
  await ir(page, casa, '/operacion/respaldos');
  await cerrado(page);
  await page.getByRole('button', { name: 'Comparar', exact: true }).first().click();
  await expect(page.getByRole('region', { name: /contra/ })).toBeVisible();
  expect(pedidos).toEqual([]);
});

test('si se entera por el error, lo dice para personas, sin aviso flotante, y cierra lo que no sirve', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await sinPuerto(page);
  await ir(page, casa, '/operacion/respaldos');
  await sw(page).getByRole('button', { name: 'Tomar respaldo' }).click();
  await cerrado(page);
  await expect(page.locator('.avisos .aviso')).toHaveCount(0);
});

test('una dirección compartida con «ahora» tampoco enseña el texto técnico', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await sinPuerto(page);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=ahora');
  await sw(page).getByRole('button', { name: 'Comparar', exact: true }).click(); // auditoría: abrir el enlace no lee el switch; se compara a mano
  await cerrado(page);
});

test('otro error se dice junto a su equipo, no encima de los botones (iPad)', async ({ page, casa }) => {
  await page.setViewportSize({ width: 834, height: 1194 });
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => r.fulfill({ status: 409, json: { codigo: 'ocupado', mensaje: 'Hay otra copia en curso', idPeticion: '-' } }));
  await ir(page, casa, '/operacion/respaldos');
  await sw(page).getByRole('button', { name: 'Comparar', exact: true }).click();
  await expect(sw(page).getByText('Hay otra copia en curso')).toBeVisible();
  await expect(page.locator('.avisos .aviso')).toHaveCount(0);
  await expect(sw(page).getByRole('button', { name: 'Tomar respaldo' })).toBeEnabled();
});

test('en iPad un aviso flotante deja libres los botones de la fila', async ({ page, casa }) => {
  await page.setViewportSize({ width: 834, height: 1194 });
  await casa.sim({ silencio: true, duraTarea: 3000 });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  await sw(page).getByRole('button', { name: 'Tomar respaldo' }).click();
  const aviso = (await page.locator('.curso [data-fila]').first().boundingBox())!;
  const tapa = await page.locator('tbody .botones .boton').evaluateAll((l, a) => l.map((e) => e.getBoundingClientRect()).filter((b) => a.x < b.right && a.x + a.width > b.left).length, aviso);
  expect(tapa).toBe(0);
});

test('lo elegido en las listas es lo que se compara', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  const s = sw(page), ops = await s.getByLabel('Segunda configuración').locator('option').evaluateAll((l) => l.map((o) => (o as HTMLOptionElement).value).filter((v) => !['ahora', 'arranque'].includes(v)));
  await s.getByLabel('Primera configuración').selectOption(ops[0]!);
  await s.getByLabel('Segunda configuración').selectOption(ops[1]!);
  const pide = page.waitForRequest((r) => r.url().includes('/respaldos/switch/comparar?'));
  await s.getByRole('button', { name: 'Comparar', exact: true }).click();
  const q = new URL((await pide).url()).searchParams;
  expect([q.get('a'), q.get('b')]).toEqual([ops[0], ops[1]]);
});

test('presencia: «Cuenta para la presencia»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.locator('tbody a', { hasText: 'iPad' }).first().click();
  await page.getByRole('button', { name: 'Editar' }).click();
  await expect(page.getByRole('dialog').getByLabel('Cuenta para la presencia')).toBeVisible();
});
