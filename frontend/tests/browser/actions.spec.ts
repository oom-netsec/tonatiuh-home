// La acción que corre se ve en todas las pantallas y no deja pedir otra; contrato 1.4 (2026-11-30).
import type { Page } from '@playwright/test';
import { login, wait, expect, go, send, test, uid } from './base';

const asks = (page: Page, action = 'cable_test', port = 'Gi0/6') => page.evaluate(([a, p]) => fetch('/api/v1/actions', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ action: a, port: p, value: null, confirmed: true }) }).then((r) => r.status), [action, port]);

test('en curso: otra pantalla dice cuál, en qué puerto y cuánto lleva; deshabilita las demás con su motivo y las suelta al terminar', async ({ page, home, context }) => {
  await home.sim({ lasts: 6000, silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await wait(page, 'Reiniciar enlace', true);
  const other = await context.newPage();
  await other.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await go(other, home, '/operations');
  await page.waitForTimeout(800);
  expect(await asks(page)).toBe(202);
  for (const p of [page, other]) await expect(p.locator('.progress')).toContainText('Probar cable en Gi0/6');
  await expect(other.locator('.progress')).toContainText(/Van [1-9] s de unos 30/);
  await wait(page, 'Reiniciar enlace', false);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await expect(page.getByText('Espera a que termine: Probar cable en Gi0/6.')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  for (const p of [page, other]) await expect(p.locator('.progress .box.in_progress')).toHaveCount(0, { timeout: 10_000 });
  await wait(page, 'Reiniciar enlace', true);
});

test('409 con detalle: quien llegó a media acción se entera de cuál es; sin detalle, queda el mensaje y se puede reintentar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  let detail: object | undefined = undefined;
  const id = uid(777);
  await page.route('**/api/v1/actions', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 409, json: { code: 'busy', message: 'Hay otra acción en curso', requestId: '-', ...(detail ? { detail } : {}) } }) : r.fallback()));
  let phase = 'in_progress';
  await page.route(`**/api/v1/actions/${id}`, (r) => r.fulfill({ json: { id, action: 'bounce', port: 'Gi0/3', phase, before: null, after: null, detail: '', start: new Date(Date.now() - 45e3).toISOString(), end: null } }));
  await send(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('alert')).toContainText('Hay otra acción en curso');
  await d.getByLabel('PIN').fill('1234');
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeEnabled();
  detail = { id, action: 'bounce', port: 'Gi0/3', start: new Date(Date.now() - 45e3).toISOString(), remainingS: 20 };
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('status')).toContainText('Espera a que termine: Reiniciar enlace en Gi0/3.');
  await expect(page.locator('.progress')).toContainText(/Van 4[5-9] s de unos 65/); // lo que falta lo dijo el servidor
  phase = 'done'; // el evento del final se perdió: se pregunta
  await expect(page.locator('.progress .box.in_progress')).toHaveCount(0, { timeout: 10_000 });
});

test('por aprobar: una MAC cambiada dice quién parece ser y se le pone, conservando lo suyo; varios de una marca, de una vez', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/devices/pending', async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await (await r.fetch()).json();
    const change = await page.evaluate(async (id) => (await (await fetch(`/api/v1/devices/${id}`)).json()).interfaces[0].mac, uid(22)).catch(() => '');
    await r.fulfill({ json: [{ ...x[0], macChangedFrom: change === x[0].mac ? null : uid(22) }, x[1], { ...x[1], mac: '00:00:5e:00:53:c1' }] });
  });
  await login(page, home);
  await go(page, home, '/devices/pending');
  await expect(page.getByText('nadie ha reconocido')).toBeVisible();
  const li = page.locator('li', { hasText: '00:00:5e:00:53:5a' }).first();
  await expect(li).toContainText('Parece ser Teléfono A, con MAC nueva');
  const before = await page.evaluate(async (id) => (await fetch(`/api/v1/devices/${id}`)).json(), uid(22));
  await li.getByRole('button', { name: 'Es otro aparato: reemplazarlo' }).click();
  await expect(page.getByRole('dialog').getByLabel('Equipo que sale')).toHaveValue(uid(22));
  await page.getByRole('dialog').getByRole('button', { name: 'Cancelar' }).click();
  await li.getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await expect(page.getByText('Teléfono A ya tiene su MAC nueva.')).toBeVisible();
  const after = await page.evaluate(async (id) => (await fetch(`/api/v1/devices/${id}`)).json(), uid(22));
  expect(after.interfaces.map((i: any) => i.mac)).toEqual(['00:00:5e:00:53:5a']);
  expect(after).toMatchObject({ name: before.name, type: before.type, location: before.location, notes: before.notes });
  const request = page.waitForRequest((r) => r.url().endsWith('/devices/pending') && r.method() === 'POST');
  await page.getByRole('button', { name: 'Aprobar todos los de Luz y Señal (2)' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Aprobar' }).click();
  expect((await request).postDataJSON()).toEqual({ macs: ['00:00:5e:00:53:5b', '00:00:5e:00:53:c1'] });
});

