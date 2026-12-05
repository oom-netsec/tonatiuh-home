// «Acciones rápidas» y «Configs» del puerto (ola 1, 2026-12-01).
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test } from './base';

const RAPIDAS = ['Prender', 'Apagar', 'Reiniciar enlace', 'Reiniciar PoE'], CONFIGS = ['Descripción', 'VLAN', 'Dar PoE', 'Cortar PoE', 'Probar cable', 'Para AP', 'Para PC', 'Programar…'];

test('dos botones juntan lo del puerto; con teclado se abre, se recorre, se cierra y el foco vuelve', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  const b = page.getByRole('button', { name: 'Acciones rápidas' }), m = page.getByRole('menu', { name: 'Acciones rápidas' });
  await expect(b).toHaveAttribute('aria-expanded', 'false');
  await b.focus();
  await page.keyboard.press('Enter');
  await expect(m.getByRole('menuitem').first()).toBeFocused();
  expect(await m.locator('[role=menuitem] b').allInnerTexts()).toEqual(RAPIDAS);
  await page.keyboard.press('End');
  await expect(m.getByRole('menuitem').last()).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(m.getByRole('menuitem').first()).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(m).toHaveCount(0);
  await expect(b).toBeFocused();
  await expect(page.locator('.detalle h2')).toBeVisible(); // Esc cerró el menú, no el puerto
  await page.keyboard.press('ArrowUp');
  await expect(m.getByRole('menuitem').last()).toBeFocused();
  await page.locator('h1').click();
  await expect(m).toHaveCount(0);
  await page.getByRole('button', { name: 'Configs' }).click();
  const c = page.getByRole('menu', { name: 'Configs' });
  expect(await c.locator('[role=menuitem] b').allInnerTexts()).toEqual(CONFIGS);
  await c.getByRole('menuitem', { name: /^VLAN/ }).click();
  await expect(page.getByRole('dialog')).toContainText('VLAN');
});

/** Acción → su motivo, o «sí». */
const estado = async (page: Page, menu: string) => {
  await page.getByRole('button', { name: menu, exact: true }).click();
  const r = await page.getByRole('menuitem').evaluateAll((l) => Object.fromEntries(l.map((e) => [e.querySelector('b')!.textContent, e.getAttribute('aria-disabled') === 'true' ? e.querySelector('span')!.textContent : 'sí'])));
  await page.keyboard.press('Escape');
  return r;
};

test('siempre todas, en el mismo orden; las que no aplican dicen por qué (prendido, apagado, sin PoE, protegido, troncal)', async ({ page, casa }) => {
  const SI = 'sí';
  await casa.sim({ puerto: { puerto: 'Gi0/10', estado: 'apagado', poe: { estado: 'apagado', clase: 0, watts: 0 } } });
  await casa.sim({ puerto: { puerto: 'Gi0/6', poe: null } });
  await casa.sim({ puerto: { puerto: 'Gi0/9', troncal: true } });
  let pedidas = 0;
  page.on('request', (r) => { if (r.method() !== 'GET' && r.url().includes('/acciones')) pedidas++; });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const en = async (n: string) => { await page.getByRole('button', { name: new RegExp(`${n}:`) }).click(); await expect(page.locator('.detalle h2')).toContainText(n); const r = [await estado(page, 'Acciones rápidas'), await estado(page, 'Configs')] as const; expect(Object.keys(r[0])).toEqual(RAPIDAS); expect(Object.keys(r[1])).toEqual(CONFIGS); await page.getByRole('button', { name: 'Todos los puertos' }).click(); return r; };
  const PLANT = { 'Para AP': SI, 'Para PC': SI, 'Programar…': SI };
  expect(await en('Gi0/10')).toEqual([{ Prender: SI, Apagar: 'Ya está apagado', 'Reiniciar enlace': 'El puerto está apagado', 'Reiniciar PoE': 'La energía ya está apagada' }, { Descripción: SI, VLAN: SI, 'Dar PoE': SI, 'Cortar PoE': 'La energía ya está apagada', 'Probar cable': 'El puerto está apagado', ...PLANT }]);
  expect(await en('Gi0/6')).toEqual([{ Prender: 'Ya está prendido', Apagar: SI, 'Reiniciar enlace': SI, 'Reiniciar PoE': 'Este puerto no da energía' }, { Descripción: SI, VLAN: SI, 'Dar PoE': 'Este puerto no da energía', 'Cortar PoE': 'Este puerto no da energía', 'Probar cable': SI, ...PLANT }]);
  expect(await en('Gi0/9')).toEqual([{ Prender: 'Ya está prendido', Apagar: SI, 'Reiniciar enlace': SI, 'Reiniciar PoE': SI }, { Descripción: SI, VLAN: 'Es troncal: su VLAN de acceso no aplica', 'Dar PoE': 'La energía ya está prendida', 'Cortar PoE': SI, 'Probar cable': SI, ...PLANT }]);
  const [r3, c3] = await en('Gi0/3');
  expect(r3.Apagar).toMatch(/^Protegido: Puerto protegido/);
  expect(c3.VLAN).toMatch(/^Protegido: /);
  expect(c3.Descripción).toBe(SI);
  expect(c3['Para PC']).toBe('En este puerto no se aplican plantillas');
  expect(c3['Programar…']).not.toBe(SI);
  // Enfocable, y tocarla o darle Enter no hace nada.
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  await page.keyboard.press('ArrowDown');
  const apagar = page.getByRole('menuitem', { name: 'Apagar Ya está apagado' });
  await expect(apagar).toBeFocused();
  await page.keyboard.press('Enter');
  await apagar.click({ force: true });
  await expect(apagar).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(pedidas).toBe(0);
});

test('sin lista, sin PIN o con otra corriendo: todas en gris con el motivo, aun con el menú abierto', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 4000 });
  let no = 'No hay PIN configurado en el ejecutor' as string | null, falla = false;
  await page.route('**/api/v1/acciones', async (r) => { if (r.request().method() !== 'GET') return r.fallback(); if (falla) return r.fulfill({ status: 503, json: { codigo: 'ejecutor', mensaje: 'El ejecutor no contesta', idPeticion: '-' } }); const x = await (await r.fetch()).json(); for (const d of x) d.motivoNo = no; await r.fulfill({ json: x }); });
  const todas = async (motivo: string) => { for (const m of ['Acciones rápidas', 'Configs']) for (const [k, v] of Object.entries(await estado(page, m))) if (!/^Para |^Programar/.test(k)) expect(v).toBe(motivo); };
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await expect(page.locator('.detalle h2')).toBeVisible();
  await todas('No hay PIN configurado en el ejecutor');
  falla = true;
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await expect(page.locator('.detalle h2')).toBeVisible();
  await page.waitForTimeout(400);
  await todas('El ejecutor no contesta');
  falla = false; no = null;
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'false');
  await page.evaluate(() => fetch('/api/v1/acciones', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ accion: 'probar_cable', puerto: 'Gi0/6', valor: null, confirmado: true }) }));
  await expect(page.getByRole('menuitem', { name: /^Apagar.*Espera a que termine: Probar cable en Gi0\/6\./ })).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'false', { timeout: 9000 });
});

test('en inglés, y un lector no ve los menús', async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await page.getByRole('button', { name: 'Quick actions' }).click();
  await expect(page.getByRole('menuitem', { name: "Already on" })).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await expect(page.locator('.detalle h2')).toBeVisible();
  await expect(page.getByRole('button', { name: /Acciones rápidas|Configs/ })).toHaveCount(0);
});

for (const [w, h] of [[390, 844], [844, 390]] as const) test(`en ${w}x${h} el menú cabe y se puede tocar`, async ({ page, casa }) => {
  await page.setViewportSize({ width: w, height: h });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).first().click();
  for (const n of ['Acciones rápidas', 'Configs']) {
    await page.getByRole('button', { name: n }).click();
    for (const o of await page.getByRole('menuitem').all()) {
      await o.evaluate((e) => e.scrollIntoView({ block: 'center' }));
      const c = (await o.boundingBox())!;
      expect(c.x).toBeGreaterThanOrEqual(0);
      expect(c.x + c.width).toBeLessThanOrEqual(w);
      expect(c.height).toBeGreaterThanOrEqual(44);
      await expect.poll(() => o.evaluate((e) => { const r = e.getBoundingClientRect(); return e.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); })).toBe(true); // que nada lo tape
    }
    await page.keyboard.press('Escape');
  }
});

test('lo que no se sabe si el switch deja se puede pedir, y se dice en el menú y en el diálogo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/9');
  await page.getByRole('button', { name: 'Configs' }).click();
  const x = page.getByRole('menuitem', { name: /^Probar cable/ });
  await expect(x).toContainText('No se sabe si el switch permite');
  await expect(x).toHaveAttribute('aria-disabled', 'false');
  await x.click();
  await expect(page.getByRole('dialog')).toContainText('necesita ccdTdrIfAction');
});
