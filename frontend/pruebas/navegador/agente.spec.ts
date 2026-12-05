// Agente de una PC o servidor (contrato 1.14): alta, rotar y revocar con PIN; la contraseña se ve una sola vez y no se guarda en ningún lado.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

const PC = uid(8), SERVIDOR = uid(7);
const seccion = (p: Page) => p.getByRole('region', { name: 'Agente' });
/** Manda el diálogo de PIN; con aviso (rotar, revocar) pide «Entiendo». Devuelve la contraseña que contestó el núcleo, si la hubo. */
async function conPin(page: Page, boton: RegExp, entiendo: boolean) {
  const d = page.getByRole('dialog');
  if (entiendo) await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  const r = page.waitForResponse((x) => /\/agente(\/rotar)?$/.test(new URL(x.url()).pathname) && x.request().method() !== 'GET');
  await d.getByRole('button', { name: boton }).click();
  const x = await r;
  await expect(d).toHaveCount(0);
  return ((await x.json()).contrasena as string | undefined) ?? '';
}
/** Lo que el navegador guarda o enseña fuera de la caja de una vez. */
const rastro = (page: Page) => page.evaluate(() => JSON.stringify([location.href, history.state, { ...localStorage }, { ...sessionStorage }]));

test('dar de alta: la contraseña se ve una vez, con copiar y su aviso; no queda en la dirección, el historial ni el almacenamiento', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${PC}`);
  const s = seccion(page);
  await expect(s).toContainText('Esta computadora no tiene agente');
  await s.getByRole('button', { name: 'Dar de alta el agente' }).click();
  await expect(page.getByRole('dialog')).toContainText('PIN');
  const clave = await conPin(page, /^Dar de alta/, false);
  expect(clave.length).toBeGreaterThanOrEqual(32);
  const una = s.getByRole('group', { name: 'Contraseña del agente' });
  await expect(una).toContainText(clave);
  await expect(una).toContainText('Cópiala ahora: no se volverá a ver');
  await expect(una).toContainText('el agente no podrá entrar hasta que el servidor la aplique');
  await expect(una.getByRole('button', { name: /Copiar/ })).toBeVisible();
  expect(await rastro(page)).not.toContain(clave);
  // El ejemplo de configuración: servidor, tema y CA, nunca la contraseña.
  const ej = s.getByRole('figure', { name: 'Ejemplo de configuración' });
  await expect(ej).toContainText('tonatiuh.local:8883');
  await expect(ej).toContainText(/tonatiuh\/agente\/agente-[0-9a-f]{32}\/estado/);
  await expect(ej).toContainText('raiz.crt');
  await expect(ej).not.toContainText(clave);
  await una.getByRole('button', { name: 'Ya la guardé' }).click();
  await expect(una).toHaveCount(0);
  expect(await page.content()).not.toContain(clave);
  await expect(s).toContainText(/agente-[0-9a-f]{32}/);
  await expect(s).toContainText('Todavía no ha publicado');
  // Hasta que el servidor lo aplica en el broker, se dice; no hay evento: se vuelve a preguntar.
  await expect(s).toContainText('Pendiente en el broker');
  await casa.sim({ broker: 'aplicado' });
  await s.getByRole('button', { name: 'Volver a preguntar' }).click();
  await expect(s).toContainText('Ya está en el broker');
  await expect(s.getByRole('button', { name: 'Volver a preguntar' })).toHaveCount(0);
  // Al volver, ya no está.
  await ir(page, casa, `/equipos/${PC}`);
  await expect(seccion(page)).toContainText(/agente-[0-9a-f]{32}/);
  expect(await page.content()).not.toContain(clave);
});

test('rotar y revocar avisan del broker antes del PIN; rotar da otra contraseña, una vez; revocar lo quita', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${SERVIDOR}`);
  const s = seccion(page);
  await expect(s).toContainText(/Último mensaje: hace/);
  await expect(s).toContainText('3 mensajes descartados');
  await s.getByRole('button', { name: 'Rotar la contraseña' }).click();
  await expect(page.getByRole('dialog')).toContainText('se reinicia el broker');
  const nueva = await conPin(page, /^Rotar/, true);
  await expect(s.getByRole('group', { name: 'Contraseña del agente' })).toContainText(nueva);
  await s.getByRole('button', { name: 'Ya la guardé' }).click();
  await s.getByRole('button', { name: 'Revocar el agente' }).click();
  await expect(page.getByRole('dialog')).toContainText('se reinicia el broker');
  await conPin(page, /^Revocar/, true);
  // Revocado en Tonatiuh; el broker lo saca cuando el servidor lo aplica.
  await expect(s).toContainText(/Revocado el .+; el broker todavía no lo saca/);
  await expect(s.getByRole('button', { name: /Rotar|Revocar|Dar de alta/ })).toHaveCount(0);
  await casa.sim({ broker: 'aplicado' });
  await s.getByRole('button', { name: 'Volver a preguntar' }).click();
  await expect(s).toContainText('Este servidor no tiene agente');
});

test('si el broker no la toma (503) no hay contraseña que enseñar, y se dice por qué', async ({ page, casa }) => {
  await casa.sim({ silencio: true, fallar: { crearAgente: [503, 'broker', 'No se pudo poner la credencial en el broker de la casa: no se dio de alta'] } });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${PC}`);
  await seccion(page).getByRole('button', { name: 'Dar de alta el agente' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: /^Dar de alta/ }).click();
  await expect(d.getByRole('alert')).toContainText('no se dio de alta');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(seccion(page).getByRole('group', { name: 'Contraseña del agente' })).toHaveCount(0);
});

test('el lector no ve nada del agente ni lo pide', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const pedidos: string[] = [];
  page.on('request', (r) => pedidos.push(r.url()));
  await entrar(page, casa, 'lector');
  await ir(page, casa, `/equipos/${SERVIDOR}`);
  await expect(page.getByRole('heading', { name: 'Ficha' })).toBeVisible();
  await expect(seccion(page)).toHaveCount(0);
  expect(pedidos.filter((u) => u.includes('/agente'))).toEqual([]);
});

test('no se ofrece en equipos que no son PC ni servidor', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`); // cámara
  await expect(page.getByRole('heading', { name: 'Ficha' })).toBeVisible();
  await expect(seccion(page)).toHaveCount(0);
});

for (const idioma of ['es', 'en']) test(`${idioma}: el agente con su contraseña a la vista cabe en 360 px y pasa AA`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, `/equipos/${PC}`);
  await seccion(page).or(page.getByRole('region', { name: 'Agent' })).getByRole('button').first().click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN', { exact: false }).first().fill('1234');
  await d.getByRole('button').last().click();
  await expect(d).toHaveCount(0);
  await page.locator('.una-vez').waitFor();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});
