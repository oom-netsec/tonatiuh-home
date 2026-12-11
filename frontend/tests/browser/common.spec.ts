// 1.20: the diagram's automatic «Dispositivos comunes» group: its devices in a grid; it is not renamed, moved or deleted; dragging one to another group leaves it there.
import { login, expect, go, test, uid } from './base';

const AUTO = '00000000-0000-4000-8000-00000000c0e5';

test('se ve debajo, con sus equipos dentro y el alto que les cabe; elegido, dice que no se toca', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network');
  const g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  await expect(g).toContainText('Dispositivos comunes');
  const box = (await g.boundingBox())!, card = (await page.locator(`.svelte-flow__node[data-id="${uid(22)}"]`).boundingBox())!;
  expect(box.height).toBeGreaterThan(card.height * 1.5); // the screen computes the height: the grid fits
  for (const n of [22, 23, 24]) {
    const b = (await page.locator(`.svelte-flow__node[data-id="${uid(n)}"]`).boundingBox())!;
    expect(b.x).toBeGreaterThanOrEqual(box.x - 1); expect(b.y).toBeGreaterThanOrEqual(box.y - 1);
    expect(b.x + b.width).toBeLessThanOrEqual(box.x + box.width + 1); expect(b.y + b.height).toBeLessThanOrEqual(box.y + box.height + 1);
  }
  await g.click({ position: { x: 30, y: 10 } });
  await expect(page.getByText(/Lo llena Tonatiuh: no se renombra, no se mueve ni se borra/)).toBeVisible();
  await expect(page.getByLabel('Título')).toHaveCount(0);
});

test('arrastrar uno a «Núcleo» lo deja ahí como nodo normal; el automático no se manda al guardar', async ({ page, home }) => {
  await home.sim({ silence: true });
  const set: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PUT' && r.url().endsWith('/network/diagrams/main')) set.push(r.postDataJSON()); });
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const tel = page.locator(`.svelte-flow__node[data-id="${uid(22)}"]`), core = page.locator(`.svelte-flow__node[data-id="${uid(60)}"]`);
  const a = (await tel.boundingBox())!, n = (await core.boundingBox())!;
  await page.mouse.move(a.x + 40, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(a.x + 30, a.y + 10, { steps: 3 });
  await page.mouse.move(n.x + n.width - 120, n.y + 80, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Diagrama guardado.')).toBeVisible();
  const b = set.at(-1);
  expect(b.groups.some((g: any) => g.id === AUTO || g.automatic)).toBe(false);
  expect(b.nodes.find((x: any) => x.device === uid(22))).toMatchObject({ group: uid(60) });
  await page.reload();
  await expect(page.locator(`.svelte-flow__node[data-id="${AUTO}"]`)).not.toContainText('Teléfono A');
});

test('los equipos del automático traen sus enlaces y se dibujan (teléfono → AP)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  const own: string[] = await page.evaluate(async (ids) => { const d = await (await fetch('/api/v1/network/diagrams/main')).json(); return d.links.filter((l: any) => ids.includes(l.a.device) || ids.includes(l.b.device)).map((l: any) => l.id); }, [uid(22), uid(23), uid(24)]);
  expect(own.length).toBeGreaterThan(0);
  await go(page, home, '/network');
  for (const id of own) await expect(page.locator(`.svelte-flow__edge[data-id="${id}"]`)).toHaveCount(1);
});

test('soltar en «Dispositivos comunes» uno que no es personal: al guardar lo dice y la tarjeta regresa a su lugar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const before = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(before.x + 40, before.y + 15);
  await page.mouse.down();
  await page.mouse.move(before.x + 30, before.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Ese grupo se llena solo con equipos personales')).toBeVisible();
  await expect.poll(async () => { const b = (await tv.boundingBox())!; return Math.abs(b.x - before.x) + Math.abs(b.y - before.y); }).toBeLessThan(4);
});

test('«Fuera del diagrama» lista a los vigentes sin nodo que no están en el automático (la televisión sin nodo), y no a los del automático', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/network/diagrams/main', async (r) => { if (r.request().method() !== 'GET') return r.continue(); const d = await (await r.fetch()).json(); await r.fulfill({ json: { ...d, nodes: d.nodes.filter((n: any) => n.device !== uid(12)) } }); });
  await login(page, home);
  await go(page, home, '/network');
  await page.getByRole('button', { name: /^Poner/ }).click();
  const drawer = page.getByRole('complementary', { name: 'Equipos que no están en el diagrama' });
  await expect(drawer).toContainText('Televisión');
  for (const n of ['Teléfono A', 'Teléfono B', 'iPad']) await expect(drawer).not.toContainText(n);
});

test('otro 400 al guardar no regresa la tarjeta: solo el de «Dispositivos comunes» (por su clave)', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/network/diagrams/main', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 400, json: { code: 'nodes', message: 'Otra cosa mal', requestId: '-' } }) : r.continue()));
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const before = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(before.x + 40, before.y + 15);
  await page.mouse.down();
  await page.mouse.move(before.x + 30, before.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  const released = (await tv.boundingBox())!;
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Otra cosa mal')).toBeVisible();
  const b = (await tv.boundingBox())!;
  expect(Math.abs(b.x - released.x) + Math.abs(b.y - released.y)).toBeLessThan(4);
});

test('respaldo: si el núcleo aún manda «nodos» con la clave de «Dispositivos comunes», la tarjeta también regresa', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/network/diagrams/main', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 400, json: { code: 'nodes', message: 'Ese grupo se llena solo con equipos personales', requestId: '-', texts: { message: { key: 'error.diagram.common_only', data: {} } } } }) : r.continue()));
  await login(page, home);
  await go(page, home, '/network');
  await page.waitForTimeout(800);
  const tv = page.locator(`.svelte-flow__node[data-id="${uid(12)}"]`), g = page.locator(`.svelte-flow__node[data-id="${AUTO}"]`);
  const before = (await tv.boundingBox())!, c = (await g.boundingBox())!;
  await page.mouse.move(before.x + 40, before.y + 15);
  await page.mouse.down();
  await page.mouse.move(before.x + 30, before.y + 10, { steps: 3 });
  await page.mouse.move(c.x + c.width - 60, c.y + c.height - 20, { steps: 12 });
  await page.mouse.up();
  await page.getByRole('button', { name: 'Guardar borrador' }).click();
  await expect(page.getByText('Ese grupo se llena solo con equipos personales')).toBeVisible();
  await expect.poll(async () => { const b = (await tv.boundingBox())!; return Math.abs(b.x - before.x) + Math.abs(b.y - before.y); }).toBeLessThan(4);
});
