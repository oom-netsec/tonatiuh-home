// 1.20: el grupo automático «Dispositivos comunes» del diagrama: sus equipos en rejilla; no se renombra, mueve ni borra; arrastrar uno a otro grupo lo deja ahí.
import { entrar, expect, ir, test, uid } from './base';

const AUTO = '00000000-0000-4000-8000-00000000c0e5';

test('se ve debajo, con sus equipos dentro y el alto que les cabe; elegido, dice que no se toca', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red');
  const g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  await expect(g).toContainText('Dispositivos comunes');
  const caja = (await g.boundingBox())!, tarjeta = (await page.locator(`.svelte-flow__node[data-id="${uid(22)}"]`).boundingBox())!;
  expect(caja.height).toBeGreaterThan(tarjeta.height * 1.5); // el alto lo calcula la pantalla: cabe la rejilla
  for (const n of [22, 23, 24]) {
    const b = (await page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`).boundingBox())!;
    expect(b.x).toBeGreaterThanOrEqual(caja.x - 1); expect(b.y).toBeGreaterThanOrEqual(caja.y - 1);
    expect(b.x + b.width).toBeLessThanOrEqual(caja.x + caja.width + 1); expect(b.y + b.height).toBeLessThanOrEqual(caja.y + caja.height + 1);
  }
  await g.click({ position: { x: 30, y: 10 } });
  await expect(page.getByText(/Lo llena Tonatiuh: no se renombra, no se mueve ni se borra/)).toBeVisible();
  await expect(page.getByLabel('Título')).toHaveCount(0);
});

test('arrastrar uno a «Núcleo» lo deja ahí como nodo normal; el automático no se manda al guardar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const puestos: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith('/red/diagramas/principal')) puestos.push(r.postDataJSON()); });
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const tel = page.locator(`.svelte-flow__node[data-id="${uid(22)}"]`), nucleo = page.locator(`.svelte-flow__node[data-id="${uid(60)}"]`);
  const a = (await tel.boundingBox())!, n = (await nucleo.boundingBox())!;
  await page.mouse.move(a.x + 40, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(a.x + 30, a.y + 10, { steps: 3 });
  await page.mouse.move(n.x + n.width - 120, n.y + 80, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  const b = puestos.at(-1);
  expect(b.grupos.some((g: any) => g.id === AUTO || g.automatico)).toBe(false);
  expect(b.nodos.find((x: any) => x.equipo === uid(22))).toMatchObject({ grupo: uid(60) });
  await page.reload();
  await expect(page.locator(`.svelte-flow__node[data-id="${AUTO}"]`)).not.toContainText('Teléfono A');
});

test('los equipos del automático traen sus enlaces y se dibujan (teléfono → AP)', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  const suyos: string[] = await page.evaluate(async (ids) => { const d = await (await fetch('/api/v1/red/diagramas/principal')).json(); return d.enlaces.filter((l: any) => ids.includes(l.a.equipo) || ids.includes(l.b.equipo)).map((l: any) => l.id); }, [uid(22), uid(23), uid(24)]);
  expect(suyos.length).toBeGreaterThan(0);
  await ir(page, casa, '/red');
  for (const id of suyos) await expect(page.locator(`.svelte-flow__edge[data-id="${id}"]`)).toHaveCount(1);
});

test('soltar en «Dispositivos comunes» uno que no es personal: al guardar lo dice y la tarjeta regresa a su lugar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const antes = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(antes.x + 40, antes.y + 15);
  await page.mouse.down();
  await page.mouse.move(antes.x + 30, antes.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Ese grupo se llena solo con equipos personales')).toBeVisible();
  await expect.poll(async () => { const b = (await tv.boundingBox())!; return Math.abs(b.x - antes.x) + Math.abs(b.y - antes.y); }).toBeLessThan(4);
});

test('«Fuera del diagrama» lista a los vigentes sin nodo que no están en el automático (la televisión sin nodo), y no a los del automático', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/red/diagramas/principal', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const d = await (await r.fetch()).json(); await r.fulfill({ json: { ...d, nodos: d.nodos.filter((n: any) => n.equipo !== uid(12)) } }); });
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.getByRole('button', { name: /^Poner/ }).click();
  const cajon = page.getByRole('complementary', { name: 'Equipos que no están en el diagrama' });
  await expect(cajon).toContainText('Televisión');
  for (const n of ['Teléfono A', 'Teléfono B', 'iPad']) await expect(cajon).not.toContainText(n);
});

test('otro 400 al guardar no regresa la tarjeta: solo el de «Dispositivos comunes» (por su clave)', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/red/diagramas/principal', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 400, json: { codigo: 'nodos', mensaje: 'Otra cosa mal', idPeticion: '-' } }) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const antes = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(antes.x + 40, antes.y + 15);
  await page.mouse.down();
  await page.mouse.move(antes.x + 30, antes.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  const soltada = (await tv.boundingBox())!;
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Otra cosa mal')).toBeVisible();
  const b = (await tv.boundingBox())!;
  expect(Math.abs(b.x - soltada.x) + Math.abs(b.y - soltada.y)).toBeLessThan(4);
});

test('respaldo: si el núcleo aún manda «nodos» con la clave de «Dispositivos comunes», la tarjeta también regresa', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/red/diagramas/principal', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 400, json: { codigo: 'nodos', mensaje: 'Ese grupo se llena solo con equipos personales', idPeticion: '-', textos: { mensaje: { clave: 'error.diagrama.solo_comunes', datos: {} } } } }) : r.continue()));
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const antes = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(antes.x + 40, antes.y + 15);
  await page.mouse.down();
  await page.mouse.move(antes.x + 30, antes.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Ese grupo se llena solo con equipos personales')).toBeVisible();
  await expect.poll(async () => { const b = (await tv.boundingBox())!; return Math.abs(b.x - antes.x) + Math.abs(b.y - antes.y); }).toBeLessThan(4);
});
