// Progress of what is sent to a device (docs/propuesta-progreso.md, contract 1.6).
import type { Page } from '@playwright/test';
import { login, wait, expect, go, send, test, uid } from './base';

const PID = uid(901);
const action = (c: object = {}) => ({ id: PID, action: 'bounce', port: 'Gi0/9', phase: 'in_progress', before: null, after: null, detail: '', start: new Date(Date.now() - 20e3).toISOString(), end: null, durationS: 65, who: 'otra', ...c });
const task = (c: object = {}) => ({ id: uid(902), task: 'backup', device: 'switch', name: 'Switch 3560-CX', phase: 'in_progress', before: null, after: null, detail: '', start: new Date().toISOString(), end: null, durationS: 30, step: 'reading', who: 'automático', ...c });
const box = (p: Page, f = '') => p.locator(`.progress .box${f}`);

test('de principio a fin: mandando, paso, cómo quedó y cuánto tardó, en las dos pantallas; el lector oye cada fase una vez', async ({ page, home, context }) => {
  await home.sim({ silence: true, lasts: 5000 });
  await login(page, home);
  await go(page, home, '/network/switch');
  const other = await context.newPage();
  await other.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await go(other, home, '/operations');
  await other.waitForTimeout(600);
  await page.evaluate(() => { const s = document.querySelector('.progress + [role=status]')!; (window as any).oyo = []; new MutationObserver(() => { const t = s.textContent!.trim(); if (t && (window as any).oyo.at(-1) !== t) (window as any).oyo.push(t); }).observe(s, { subtree: true, childList: true, characterData: true }); });
  await page.route('**/api/v1/actions', async (r) => { if (r.request().method() === 'POST') await new Promise((ok) => setTimeout(ok, 900)); await r.fallback(); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send(page, 'Acciones rápidas', 'Reiniciar enlace');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar enlace' }).click();
  await expect(d.getByRole('button', { name: 'Mandando…' })).toBeDisabled();
  await expect(box(page)).toContainText('Reiniciar enlace en Gi0/9');
  await expect(box(page)).toContainText('Mandando…');
  await expect(d).toHaveCount(0);
  for (const p of [page, other]) {
    await expect(box(p, '.in_progress')).toContainText(/Esperando unos segundos · Van \d s de unos 65/);
    await expect(box(p, '.in_progress')).not.toContainText('La mandó'); // it was sent by whoever is viewing it
  }
  await expect(box(page, '.in_progress').locator('.line')).toBeVisible();
  for (const p of [page, other]) {
    await expect(box(p, '.done')).toContainText(/Reiniciar enlace en Gi0\/9.*reiniciado: arriba · \d s.*Listo: ya puedes mandar otra\./, { timeout: 9000 });
    await expect(p.locator('.notices .warning')).toHaveCount(0); // the strip says it, not a separate notice
  }
  await wait(page, 'Reiniciar enlace', true);
  await expect(box(page)).toHaveCount(0, { timeout: 9000 });
  const oyo: string[] = await page.evaluate(() => (window as any).oyo);
  expect(oyo.length).toBeLessThanOrEqual(8); // sending, start, four steps and end
  expect(oyo.filter((t) => /Van \d/.test(t))).toEqual([]);
  expect(oyo.at(-1)).toContain('Listo: ya puedes mandar otra.');
});

test('quien abre a media acción la ve, con el paso, lo que lleva y quién la mandó; y no puede pedir otra', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/home', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), action: action({ step: 'waiting_for_link' }) } }));
  await page.route(`**/api/v1/actions/${PID}`, (r) => r.fulfill({ json: action({ step: 'waiting_for_link' }) }));
  await login(page, home);
  await go(page, home, '/network/switch');
  await expect(box(page)).toContainText(/Reiniciar enlace en Gi0\/9.*Esperando que suba el enlace · Van 2\d s de unos 65.*La mandó otra/);
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await wait(page, 'Reiniciar enlace', false);
});

test('falló: se queda hasta cerrarla, dice por qué y deja mandar otra; un paso desconocido no rompe', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.waitForTimeout(500);
  await home.sim({ event: 'action', data: action({ step: 'bailando' }) });
  await expect(box(page, '.in_progress')).toContainText('Van 20 s de unos 65');
  await home.sim({ event: 'action', data: action({ phase: 'failed', detail: 'el enlace no subió', end: new Date().toISOString() }) });
  await expect(box(page, '.failed')).toContainText(/Falló: el enlace no subió · 2\d s.*Ya puedes mandar otra\./);
  await page.waitForTimeout(8000);
  await expect(box(page, '.failed')).toBeVisible();
  await home.sim({ event: 'action', data: action() }); // repeated on resume: already finished
  await box(page, '.failed').getByRole('button', { name: 'Quitar' }).click();
  await expect(box(page)).toHaveCount(0);
});

test('tarda más de lo normal: lo dice y la barra no se llena', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  await home.sim({ event: 'action', data: action({ start: new Date(Date.now() - 80e3).toISOString() }) });
  await expect(box(page)).toContainText('tarda más de lo normal');
  expect(await box(page).locator('.line b').evaluate((e) => new DOMMatrix(getComputedStyle(e).transform).a)).toBeLessThan(0.98);
});

test('tareas: no bloquean el switch; si el resumen ya no las trae, no se supo cómo acabaron; las viejas no son noticia', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await page.waitForTimeout(500);
  await home.sim({ event: 'task', data: task() });
  await expect(box(page)).toContainText(/Respaldo: Switch 3560-CX.*Leyendo · Van \d s de unos 30.*Automática/);
  await wait(page, 'Reiniciar enlace', true);
  await home.sim({ summary: true }); // just started: that summary may have been built earlier
  await page.waitForTimeout(600);
  await expect(box(page, '.in_progress')).toBeVisible();
  await page.waitForTimeout(5000);
  await home.sim({ summary: true });
  await expect(box(page, '.failed')).toContainText('No se supo cómo terminó');
  await home.sim({ event: 'task', data: task({ id: uid(903), phase: 'done', detail: 'saved', start: new Date(Date.now() - 700e3).toISOString(), end: new Date(Date.now() - 600e3).toISOString() }) });
  await page.waitForTimeout(500);
  await expect(box(page)).toHaveCount(1);
});

for (const language of ['es', 'en']) test(`${language}: una falla y, pegado, un resumen que ya no la trae: se enseña la falla`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'admin', { language });
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  await home.sim({ event: 'task', data: task() });
  await page.waitForTimeout(5500);
  await home.sim({ event: 'task', data: task({ phase: 'failed', detail: 'el equipo no contestó', end: new Date().toISOString() }), summary: true });
  await expect(box(page, '.failed')).toContainText('el equipo no contestó');
  await page.waitForTimeout(1500);
  await expect(box(page, '.failed')).toContainText('el equipo no contestó');
});

test('inglés con el catálogo lento: la falla espera su texto y ningún resumen la pierde', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  await home.sim({ event: 'task', data: task() });
  await page.waitForTimeout(5500);
  await page.route('**/*.js', async (r) => { await new Promise((ok) => setTimeout(ok, 2500)); await r.continue(); });
  await home.sim({ event: 'task', data: task({ phase: 'failed', detail: 'la impresora no contestó', end: new Date().toISOString(), texts: { detail: { key: 'error.no_hay_tal', data: {} } } }), summary: true });
  await page.evaluate(() => { (window as any).saw = []; new MutationObserver(() => (window as any).saw.push(document.querySelector('.progress')!.textContent)).observe(document.querySelector('.progress')!, { subtree: true, childList: true, characterData: true }); });
  await expect(box(page, '.failed')).toContainText('la impresora no contestó', { timeout: 8000 });
  expect((await page.evaluate(() => (window as any).saw as string[])).filter((t) => t.includes('known how it ended'))).toEqual([]);
});

test('más de 300 s: dice que no se supo, y si llega su final verdadero, manda', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  await home.sim({ event: 'task', data: task({ start: new Date(Date.now() - 310e3).toISOString() }) });
  await expect(box(page, '.failed')).toContainText('No se supo cómo terminó');
  await home.sim({ summary: { tasks: [task({ start: new Date(Date.now() - 310e3).toISOString() })] } });
  await page.waitForTimeout(1500);
  await expect(box(page, '.failed')).toContainText('No se supo cómo terminó'); // does not flip back and forth
  await home.sim({ event: 'task', data: task({ phase: 'done', detail: 'guardado 20261129-180012', start: new Date(Date.now() - 310e3).toISOString(), end: new Date().toISOString() }) });
  await expect(box(page, '.done')).toContainText('guardado 20261129-180012');
  await expect(box(page)).toHaveCount(1);
});

test('lo ajeno no borra mi «Mandando…»; Esc con el envío en vuelo no libera los menús ni toca otro diálogo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.route('**/api/v1/actions', async (r) => { if (r.request().method() === 'POST') { await new Promise((ok) => setTimeout(ok, 4000)); await r.fulfill({ status: 401, json: { code: 'pin', message: 'Ese PIN no es', requestId: '-' } }); } else await r.fallback(); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send(page, 'Acciones rápidas', 'Reiniciar enlace');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar enlace' }).click();
  await home.sim({ event: 'task', data: task() });
  await expect(box(page)).toHaveCount(2);
  await expect(box(page).first()).toContainText(/Reiniciar enlace en Gi0\/9.*Mandando…/);
  await page.keyboard.press('Escape');
  await expect(d).toHaveCount(0);
  await wait(page, 'Reiniciar enlace', false);
  await expect(page.getByText('Espera a que termine: Reiniciar enlace en Gi0/9.')).toBeVisible();
  await expect(page.locator('.notices .warning')).toContainText('Ese PIN no es', { timeout: 6000 }); // the dialog is gone: it is said separately
  await wait(page, 'Reiniciar enlace', true);
});

test('un diálogo abierto mientras contesta el primero conserva lo escrito', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations/backups');
  let n = 0;
  await page.route('**/api/v1/backups/switch/*', async (r) => { if (r.request().method() !== 'DELETE') return r.fallback(); n++; await new Promise((ok) => setTimeout(ok, 2000)); await r.fulfill({ status: 204 }); });
  const remove = page.locator('tbody').first().getByRole('button', { name: /Borrar/ });
  await remove.nth(0).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Borrar' }).click();
  await page.keyboard.press('Escape');
  await expect(d).toHaveCount(0);
  await remove.nth(1).click();
  await expect(d.getByRole('button', { name: 'Borrar' })).toBeVisible();
  await d.getByLabel('PIN').fill('5678');
  await page.waitForTimeout(2500);
  expect(n).toBe(1);
  await expect(d).toBeVisible();
  await expect(d.getByLabel('PIN')).toHaveValue('5678');
});

test('el final antes que la respuesta: el resultado del cable se abre igual', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 300 });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.route('**/api/v1/actions', async (r) => { if (r.request().method() !== 'POST') return r.fallback(); const x = await r.fetch(); await new Promise((ok) => setTimeout(ok, 2500)); await r.fulfill({ response: x }); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send(page, 'Configs', 'Probar cable');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Probar cable' }).click();
  await expect(page.getByRole('dialog', { name: 'Prueba de cable: Gi0/9' }).getByRole('listitem')).toHaveCount(4, { timeout: 8000 });
});

test('respaldo y luz: principio y final en la franja; una falla se dice una vez', async ({ page, home, context }) => {
  await home.sim({ silence: true, taskLasts: 2500 });
  await login(page, home);
  await go(page, home, '/operations/backups');
  const other = await context.newPage();
  await other.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  // The other screen's list answers late, always: its title is there before its rows (a loaded machine, all.sh at 8ce9d2f).
  await other.route('**/api/v1/backups', async (r) => { await new Promise((ok) => setTimeout(ok, 1000)); await r.continue(); });
  await go(other, home, '/operations/backups');
  await expect(other.locator('tbody tr').first()).toBeVisible(); // count the list once it is there, not the loading skeleton
  const before = await other.locator('tbody tr').count();
  await page.getByRole('button', { name: 'Tomar respaldo' }).first().click();
  for (const p of [page, other]) await expect(box(p, '.in_progress')).toContainText(/Respaldo: .*Leyendo/);
  for (const p of [page, other]) await expect(box(p, '.done')).toContainText('guardado 20261129-180000', { timeout: 6000 });
  await expect(other.locator('tbody tr')).toHaveCount(before + 1); // and the other screen's list caught up
  await go(page, home, '/devices/connectors');
  await home.sim({ taskLasts: 200, badTask: 'la impresora no aceptó el cambio de luz' });
  await page.getByRole('button', { name: /la luz/ }).click();
  await expect(box(page, '.failed')).toContainText('Falló: la impresora no aceptó el cambio de luz');
  await page.waitForTimeout(600);
  await expect(page.locator('.notices .warning')).toHaveCount(0);
});

test('reloj distinto: lo que lleva sale del reloj del servidor', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  const far = Date.now() + 3600e3;
  await home.sim({ event: 'heartbeat', data: { when: new Date(far).toISOString() } });
  await home.sim({ event: 'action', data: action({ start: new Date(far - 12e3).toISOString() }) });
  await expect(box(page)).toContainText(/Van 1[2-4] s de unos 65/);
});

test('sin movimiento no hay barra; en teléfono cabe, en inglés y sin taparse con un aviso', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 640 });
  await login(page, home, 'admin', { language: 'en', reduceMotion: true });
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  await home.sim({ event: 'action', data: action({ action: 'cable_test', step: 'waiting_for_link' }) });
  await home.sim({ event: 'task', data: task() });
  await expect(box(page).first()).toContainText(/Test cable on Gi0\/9.*Waiting for the link to come up · 2\d s of about 65.*Sent by otra/);
  await expect(box(page).nth(1)).toContainText(/Backup: Switch 3560-CX.*Reading/);
  await expect(page.locator('.line').first()).toBeHidden();
  for (const b of await Promise.all([0, 1].map((i) => box(page).nth(i).boundingBox()))) { expect(b!.x).toBeGreaterThanOrEqual(0); expect(b!.x + b!.width).toBeLessThanOrEqual(360); }
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  const height = (await page.locator('.progress').boundingBox())!;
  const warning = await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector('.notices')!).bottom));
  expect(640 - warning).toBeLessThanOrEqual(height.y);
});

test('la pared la enseña sin botones y lo que falló se quita solo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.clock.install();
  await login(page, home);
  await go(page, home, '/wall');
  await page.clock.runFor(2000);
  await home.sim({ event: 'action', data: action({ phase: 'failed', detail: 'el enlace no subió', end: new Date().toISOString() }) });
  await expect(box(page, '.failed')).toContainText('Falló: el enlace no subió');
  await expect(box(page)).not.toContainText('Ya puedes');
  await expect(box(page).getByRole('button')).toHaveCount(0);
  await page.clock.runFor(31_000);
  await expect(box(page)).toHaveCount(0);
});
