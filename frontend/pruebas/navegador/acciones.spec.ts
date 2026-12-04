// La acción que corre se ve en todas las pantallas y no deja pedir otra; contrato 1.4 (2026-11-30).
import type { Page } from '@playwright/test';
import { entrar, espera, expect, ir, mandar, test, uid } from './base';

const pide = (page: Page, accion = 'probar_cable', puerto = 'Gi0/6') => page.evaluate(([a, p]) => fetch('/api/v1/acciones', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ accion: a, puerto: p, valor: null, confirmado: true }) }).then((r) => r.status), [accion, puerto]);

test('en curso: otra pantalla dice cuál, en qué puerto y cuánto lleva; deshabilita las demás con su motivo y las suelta al terminar', async ({ page, casa, context }) => {
  await casa.sim({ dura: 6000, silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await espera(page, 'Reiniciar enlace', true);
  const otra = await context.newPage();
  await otra.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await ir(otra, casa, '/operacion');
  await page.waitForTimeout(800);
  expect(await pide(page)).toBe(202);
  for (const p of [page, otra]) await expect(p.locator('.curso')).toContainText('Probar cable en Gi0/6');
  await expect(otra.locator('.curso')).toContainText(/Van [1-9] s de unos 30/);
  await espera(page, 'Reiniciar enlace', false);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await expect(page.getByText('Espera a que termine: Probar cable en Gi0/6.')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  for (const p of [page, otra]) await expect(p.locator('.curso .caja.en_curso')).toHaveCount(0, { timeout: 10_000 });
  await espera(page, 'Reiniciar enlace', true);
});

test('409 con detalle: quien llegó a media acción se entera de cuál es; sin detalle, queda el mensaje y se puede reintentar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  let detalle: object | undefined = undefined;
  const id = uid(777);
  await page.route('**/api/v1/acciones', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 409, json: { codigo: 'ocupado', mensaje: 'Hay otra acción en curso', idPeticion: '-', ...(detalle ? { detalle } : {}) } }) : r.fallback()));
  let fase = 'en_curso';
  await page.route(`**/api/v1/acciones/${id}`, (r) => r.fulfill({ json: { id, accion: 'bounce', puerto: 'Gi0/3', fase, antes: null, despues: null, detalle: '', inicio: new Date(Date.now() - 45e3).toISOString(), fin: null } }));
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('alert')).toContainText('Hay otra acción en curso');
  await d.getByLabel('PIN').fill('1234');
  await expect(d.getByRole('button', { name: 'Reiniciar PoE' })).toBeEnabled();
  detalle = { id, accion: 'bounce', puerto: 'Gi0/3', inicio: new Date(Date.now() - 45e3).toISOString(), restanteS: 20 };
  await d.getByRole('button', { name: 'Reiniciar PoE' }).click();
  await expect(d.getByRole('status')).toContainText('Espera a que termine: Reiniciar enlace en Gi0/3.');
  await expect(page.locator('.curso')).toContainText(/Van 4[5-9] s de unos 65/); // lo que falta lo dijo el servidor
  fase = 'hecha'; // el evento del final se perdió: se pregunta
  await expect(page.locator('.curso .caja.en_curso')).toHaveCount(0, { timeout: 10_000 });
});

test('por aprobar: una MAC cambiada dice quién parece ser y se le pone, conservando lo suyo; varios de una marca, de una vez', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/equipos/por-aprobar', async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await (await r.fetch()).json();
    const cambio = await page.evaluate(async (id) => (await (await fetch(`/api/v1/equipos/${id}`)).json()).interfaces[0].mac, uid(22)).catch(() => '');
    await r.fulfill({ json: [{ ...x[0], macCambiadaDe: cambio === x[0].mac ? null : uid(22) }, x[1], { ...x[1], mac: '00:00:5e:00:53:c1' }] });
  });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  await expect(page.getByText('nadie ha reconocido')).toBeVisible();
  const li = page.locator('li', { hasText: '00:00:5e:00:53:5a' }).first();
  await expect(li).toContainText('Parece ser Teléfono A, con MAC nueva');
  const antes = await page.evaluate(async (id) => (await fetch(`/api/v1/equipos/${id}`)).json(), uid(22));
  await li.getByRole('button', { name: 'Es otro aparato: reemplazarlo' }).click();
  await expect(page.getByRole('dialog').getByLabel('Equipo que sale')).toHaveValue(uid(22));
  await page.getByRole('dialog').getByRole('button', { name: 'Cancelar' }).click();
  await li.getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Ponerle esta MAC' }).click();
  await expect(page.getByText('Teléfono A ya tiene su MAC nueva.')).toBeVisible();
  const despues = await page.evaluate(async (id) => (await fetch(`/api/v1/equipos/${id}`)).json(), uid(22));
  expect(despues.interfaces.map((i: any) => i.mac)).toEqual(['00:00:5e:00:53:5a']);
  expect(despues).toMatchObject({ nombre: antes.nombre, tipo: antes.tipo, lugar: antes.lugar, notas: antes.notas });
  const pedido = page.waitForRequest((r) => r.url().endsWith('/equipos/por-aprobar') && r.method() === 'POST');
  await page.getByRole('button', { name: 'Aprobar todos los de Luz y Señal (2)' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Aprobar' }).click();
  expect((await pedido).postDataJSON()).toEqual({ macs: ['00:00:5e:00:53:5b', '00:00:5e:00:53:c1'] });
});

test('la Pi: si no se sabe si se frenó, no dice «sin frenarse»', async ({ page, casa }) => {
  let x: object = { frenoConocido: false };
  await page.route('**/api/v1/operacion/pi', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), ...x } }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await expect(page.getByText('No se sabe si se ha frenado.')).toBeVisible();
  await expect(page.getByText('Buen voltaje')).toBeVisible();
  await expect(page.getByText('sin frenarse')).toHaveCount(0);
  x = { frenoConocido: false, frenadaAhora: true, frenadaDesdeArranque: true };
  await ir(page, casa, '/operacion');
  await expect(page.getByText('No se sabe si se ha frenado.')).toBeVisible();
  await expect(page.getByText(/Frenada ahora|Se frenó/)).toHaveCount(0);
  x = { frenoConocido: true };
  await ir(page, casa, '/operacion');
  await expect(page.getByText('Buen voltaje y sin frenarse.')).toBeVisible();
});
