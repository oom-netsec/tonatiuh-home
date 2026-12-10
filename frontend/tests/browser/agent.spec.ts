// Agente de una PC o servidor: alta, rotar y revocar con PIN; la contraseña se ve una sola vez y no se guarda en ningún lado.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

const PC = uid(8), SERVER = uid(7);
const section = (p: Page) => p.getByRole('region', { name: 'Agente' });
/** Manda el diálogo de PIN; con aviso (rotar, revocar) pide «Entiendo». Devuelve la contraseña que contestó el núcleo, si la hubo. */
async function withPin(page: Page, button: RegExp, understood: boolean) {
  const d = page.getByRole('dialog');
  if (understood) await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  const r = page.waitForResponse((x) => /\/agent(\/rotate)?$/.test(new URL(x.url()).pathname) && x.request().method() !== 'GET');
  await d.getByRole('button', { name: button }).click();
  const x = await r;
  await expect(d).toHaveCount(0);
  return ((await x.json()).password as string | undefined) ?? '';
}
/** Lo que el navegador guarda o enseña fuera de la caja de una vez. */
const trail = (page: Page) => page.evaluate(() => JSON.stringify([location.href, history.state, { ...localStorage }, { ...sessionStorage }]));

test('dar de alta: la contraseña se ve una vez, con copiar y su aviso; no queda en la dirección, el historial ni el almacenamiento', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${PC}`);
  const s = section(page);
  await expect(s).toContainText('Esta computadora no tiene agente');
  await s.getByRole('button', { name: 'Dar de alta el agente' }).click();
  await expect(page.getByRole('dialog')).toContainText('PIN');
  const key = await withPin(page, /^Dar de alta/, false);
  expect(key.length).toBeGreaterThanOrEqual(32);
  const a = s.getByRole('group', { name: 'Contraseña del agente' });
  await expect(a).toContainText(key);
  await expect(a).toContainText('Cópiala ahora: no se volverá a ver');
  await expect(a).toContainText('el agente no podrá entrar hasta que el servidor la aplique');
  await expect(a.getByRole('button', { name: /Copiar/ })).toBeVisible();
  expect(await trail(page)).not.toContain(key);
  // El ejemplo de configuración: servidor, tema y CA, nunca la contraseña.
  const ex = s.getByRole('figure', { name: 'Ejemplo de configuración' });
  await expect(ex).toContainText('tonatiuh.local:8883');
  await expect(ex).toContainText(/tonatiuh\/agent\/agente-[0-9a-f]{32}\/state/);
  await expect(ex).toContainText('raiz.crt');
  await expect(ex).not.toContainText(key);
  await a.getByRole('button', { name: 'Ya la guardé' }).click();
  await expect(a).toHaveCount(0);
  expect(await page.content()).not.toContain(key);
  await expect(s).toContainText(/agente-[0-9a-f]{32}/);
  await expect(s).toContainText('Todavía no ha publicado');
  // Hasta que el servidor lo aplica en el broker, se dice; no hay evento: se vuelve a preguntar.
  await expect(s).toContainText('Pendiente en el broker');
  await home.sim({ broker: 'applied' });
  await s.getByRole('button', { name: 'Volver a preguntar' }).click();
  await expect(s).toContainText('Ya está en el broker');
  await expect(s.getByRole('button', { name: 'Volver a preguntar' })).toHaveCount(0);
  // Al volver, ya no está.
  await go(page, home, `/devices/${PC}`);
  await expect(section(page)).toContainText(/agente-[0-9a-f]{32}/);
  expect(await page.content()).not.toContain(key);
});

test('rotar y revocar avisan del broker antes del PIN; rotar da otra contraseña, una vez; revocar lo quita', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${SERVER}`);
  const s = section(page);
  await expect(s).toContainText(/Último mensaje: hace/);
  await expect(s).toContainText('3 mensajes descartados');
  await s.getByRole('button', { name: 'Rotar la contraseña' }).click();
  await expect(page.getByRole('dialog')).toContainText('se reinicia el broker');
  const fresh = await withPin(page, /^Rotar/, true);
  await expect(s.getByRole('group', { name: 'Contraseña del agente' })).toContainText(fresh);
  await s.getByRole('button', { name: 'Ya la guardé' }).click();
  await s.getByRole('button', { name: 'Revocar el agente' }).click();
  await expect(page.getByRole('dialog')).toContainText('se reinicia el broker');
  await withPin(page, /^Revocar/, true);
  // Revocado en Tonatiuh; el broker lo saca cuando el servidor lo aplica.
  await expect(s).toContainText(/Revocado el .+; el broker todavía no lo saca/);
  await expect(s.getByRole('button', { name: /Rotar|Revocar|Dar de alta/ })).toHaveCount(0);
  await home.sim({ broker: 'applied' });
  await s.getByRole('button', { name: 'Volver a preguntar' }).click();
  await expect(s).toContainText('Este servidor no tiene agente');
});

test('si el broker no la toma (503) no hay contraseña que enseñar, y se dice por qué', async ({ page, home }) => {
  await home.sim({ silence: true, fail: { createAgent: [503, 'broker', 'No se pudo poner la credencial en el broker de la casa: no se dio de alta'] } });
  await login(page, home);
  await go(page, home, `/devices/${PC}`);
  await section(page).getByRole('button', { name: 'Dar de alta el agente' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: /^Dar de alta/ }).click();
  await expect(d.getByRole('alert')).toContainText('no se dio de alta');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(section(page).getByRole('group', { name: 'Contraseña del agente' })).toHaveCount(0);
});

test('el lector no ve nada del agente ni lo pide', async ({ page, home }) => {
  await home.sim({ silence: true });
  const requests: string[] = [];
  page.on('request', (r) => requests.push(r.url()));
  await login(page, home, 'viewer');
  await go(page, home, `/devices/${SERVER}`);
  await expect(page.getByRole('heading', { name: 'Ficha' })).toBeVisible();
  await expect(section(page)).toHaveCount(0);
  expect(requests.filter((u) => u.includes('/agent'))).toEqual([]);
});

test('no se ofrece en equipos que no son PC ni servidor', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${uid(14)}`); // cámara
  await expect(page.getByRole('heading', { name: 'Ficha' })).toBeVisible();
  await expect(section(page)).toHaveCount(0);
});

for (const language of ['es', 'en']) test(`${language}: el agente con su contraseña a la vista cabe en 360 px y pasa AA`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 800 });
  await login(page, home, 'admin', { language });
  await go(page, home, `/devices/${PC}`);
  await section(page).or(page.getByRole('region', { name: 'Agent' })).getByRole('button').first().click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN', { exact: false }).first().fill('1234');
  await d.getByRole('button').last().click();
  await expect(d).toHaveCount(0);
  await page.locator('.a-time').waitFor();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
  expect(r.violations.map((v) => v.id)).toEqual([]);
});
