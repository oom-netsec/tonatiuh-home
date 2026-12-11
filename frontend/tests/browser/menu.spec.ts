// The port's «Acciones rápidas» and «Configs» (wave 1, 2026-12-01).
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

const QUICK = ['Prender', 'Apagar', 'Reiniciar enlace', 'Reiniciar PoE'], CONFIGS = ['Descripción', 'VLAN', 'Dar PoE', 'Cortar PoE', 'Probar cable', 'Para AP', 'Para PC', 'Programar…'];

test('dos botones juntan lo del puerto; con teclado se abre, se recorre, se cierra y el foco vuelve', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  const b = page.getByRole('button', { name: 'Acciones rápidas' }), m = page.getByRole('menu', { name: 'Acciones rápidas' });
  await expect(b).toHaveAttribute('aria-expanded', 'false');
  await b.focus();
  await page.keyboard.press('Enter');
  await expect(m.getByRole('menuitem').first()).toBeFocused();
  expect(await m.locator('[role=menuitem] b').allInnerTexts()).toEqual(QUICK);
  await page.keyboard.press('End');
  await expect(m.getByRole('menuitem').last()).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(m.getByRole('menuitem').first()).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(m).toHaveCount(0);
  await expect(b).toBeFocused();
  await expect(page.locator('.detail h2')).toBeVisible(); // Esc closed the menu, not the port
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

/** Action → its reason, or «sí». */
const state = async (page: Page, menu: string) => {
  await page.getByRole('button', { name: menu, exact: true }).click();
  const r = await page.getByRole('menuitem').evaluateAll((l) => Object.fromEntries(l.map((e) => [e.querySelector('b')!.textContent, e.getAttribute('aria-disabled') === 'true' ? e.querySelector('span')!.textContent : 'sí'])));
  await page.keyboard.press('Escape');
  return r;
};

test('siempre todas, en el mismo orden; las que no aplican dicen por qué (prendido, apagado, sin PoE, protegido, troncal)', async ({ page, home }) => {
  const YES = 'sí';
  await home.sim({ port: { port: 'Gi0/10', state: 'off', poe: { state: 'off', class: 0, watts: 0 } } });
  await home.sim({ port: { port: 'Gi0/6', poe: null } });
  await home.sim({ port: { port: 'Gi0/9', trunk: true } });
  let requested = 0;
  page.on('request', (r) => { if (r.method() !== 'GET' && r.url().includes('/actions')) requested++; });
  await login(page, home);
  await go(page, home, '/network/switch');
  const en = async (n: string) => { await page.getByRole('button', { name: new RegExp(`${n}:`) }).click(); await expect(page.locator('.detail h2')).toContainText(n); const r = [await state(page, 'Acciones rápidas'), await state(page, 'Configs')] as const; expect(Object.keys(r[0])).toEqual(QUICK); expect(Object.keys(r[1])).toEqual(CONFIGS); await page.getByRole('button', { name: 'Todos los puertos' }).click(); return r; };
  const PLANT = { 'Para AP': YES, 'Para PC': YES, 'Programar…': YES };
  expect(await en('Gi0/10')).toEqual([{ Prender: YES, Apagar: 'Ya está apagado', 'Reiniciar enlace': 'El puerto está apagado', 'Reiniciar PoE': 'La energía ya está apagada' }, { Descripción: YES, VLAN: YES, 'Dar PoE': YES, 'Cortar PoE': 'La energía ya está apagada', 'Probar cable': 'El puerto está apagado', ...PLANT }]);
  expect(await en('Gi0/6')).toEqual([{ Prender: 'Ya está prendido', Apagar: YES, 'Reiniciar enlace': YES, 'Reiniciar PoE': 'Este puerto no da energía' }, { Descripción: YES, VLAN: YES, 'Dar PoE': 'Este puerto no da energía', 'Cortar PoE': 'Este puerto no da energía', 'Probar cable': YES, ...PLANT }]);
  expect(await en('Gi0/9')).toEqual([{ Prender: 'Ya está prendido', Apagar: YES, 'Reiniciar enlace': YES, 'Reiniciar PoE': YES }, { Descripción: YES, VLAN: 'Es troncal: su VLAN de acceso no aplica', 'Dar PoE': 'La energía ya está prendida', 'Cortar PoE': YES, 'Probar cable': YES, ...PLANT }]);
  const [r3, c3] = await en('Gi0/2');
  expect(r3.Apagar).toMatch(/^Protegido: Puerto protegido/);
  expect(c3.VLAN).toMatch(/^Protegido: /);
  expect(c3.Descripción).toBe(YES);
  expect(c3['Para PC']).toBe('En este puerto no se aplican plantillas');
  expect(c3['Programar…']).not.toBe(YES);
  // Focusable, and tapping it or pressing Enter does nothing.
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  await page.keyboard.press('ArrowDown');
  const off = page.getByRole('menuitem', { name: 'Apagar Ya está apagado' });
  await expect(off).toBeFocused();
  await page.keyboard.press('Enter');
  await off.click({ force: true });
  await expect(off).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(requested).toBe(0);
});

test('sin lista, sin PIN o con otra corriendo: todas en gris con el motivo, aun con el menú abierto', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 4000 });
  let not = 'No hay PIN configurado en el ejecutor' as string | null, failure = false;
  await page.route('**/api/v1/actions', async (r) => { if (r.request().method() !== 'GET') return r.fallback(); if (failure) return r.fulfill({ status: 503, json: { code: 'executor', message: 'El ejecutor no contesta', requestId: '-' } }); const x = await (await r.fetch()).json(); for (const d of x) d.whyNot = not; await r.fulfill({ json: x }); });
  const all = async (reason: string) => { for (const m of ['Acciones rápidas', 'Configs']) for (const [k, v] of Object.entries(await state(page, m))) if (!/^Para |^Programar/.test(k)) expect(v).toBe(reason); };
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/9');
  await expect(page.locator('.detail h2')).toBeVisible();
  await all('No hay PIN configurado en el ejecutor');
  failure = true;
  await go(page, home, '/network/switch?port=Gi0/9');
  await expect(page.locator('.detail h2')).toBeVisible();
  await page.waitForTimeout(400);
  await all('El ejecutor no contesta');
  failure = false; not = null;
  await go(page, home, '/network/switch?port=Gi0/9');
  await page.getByRole('button', { name: 'Acciones rápidas' }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'false');
  await page.evaluate(() => fetch('/api/v1/actions', { method: 'POST', headers: { 'content-type': 'application/json', 'x-pin': '1234' }, body: JSON.stringify({ action: 'cable_test', port: 'Gi0/6', value: null, confirmed: true }) }));
  await expect(page.getByRole('menuitem', { name: /^Apagar.*Espera a que termine: Probar cable en Gi0\/6\./ })).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'false', { timeout: 9000 });
});

test('en inglés, y un lector no ve los menús', async ({ page, home }) => {
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/network/switch?port=Gi0/9');
  await page.getByRole('button', { name: 'Quick actions' }).click();
  await expect(page.getByRole('menuitem', { name: "Already on" })).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await login(page, home, 'viewer');
  await go(page, home, '/network/switch?port=Gi0/9');
  await expect(page.locator('.detail h2')).toBeVisible();
  await expect(page.getByRole('button', { name: /Acciones rápidas|Configs/ })).toHaveCount(0);
});

for (const [w, h] of [[390, 844], [844, 390]] as const) test(`en ${w}x${h} el menú cabe y se puede tocar`, async ({ page, home }) => {
  await page.setViewportSize({ width: w, height: h });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).first().click();
  for (const n of ['Acciones rápidas', 'Configs']) {
    await page.getByRole('button', { name: n }).click();
    for (const or of await page.getByRole('menuitem').all()) {
      await or.evaluate((e) => e.scrollIntoView({ block: 'center' }));
      const c = (await or.boundingBox())!;
      expect(c.x).toBeGreaterThanOrEqual(0);
      expect(c.x + c.width).toBeLessThanOrEqual(w);
      expect(c.height).toBeGreaterThanOrEqual(44);
      await expect.poll(() => or.evaluate((e) => { const r = e.getBoundingClientRect(); return e.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); })).toBe(true); // nothing covers it
    }
    await page.keyboard.press('Escape');
  }
});

test('lo que no se sabe si el switch deja se puede pedir, y se dice en el menú y en el diálogo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/9');
  await page.getByRole('button', { name: 'Configs' }).click();
  const x = page.getByRole('menuitem', { name: /^Probar cable/ });
  await expect(x).toContainText('No se sabe si el switch permite');
  await expect(x).toHaveAttribute('aria-disabled', 'false');
  await x.click();
  await expect(page.getByRole('dialog')).toContainText('necesita ccdTdrIfAction');
});
