// Progreso de lo que se le manda a un equipo (docs/propuesta-progreso.md, contrato 1.6).
import type { Page } from '@playwright/test';
import { entrar, espera, expect, ir, mandar, test, uid } from './base';

const PID = uid(901);
const accion = (c: object = {}) => ({ id: PID, accion: 'bounce', puerto: 'Gi0/9', fase: 'en_curso', antes: null, despues: null, detalle: '', inicio: new Date(Date.now() - 20e3).toISOString(), fin: null, duraS: 65, quien: 'otra', ...c });
const tarea = (c: object = {}) => ({ id: uid(902), tarea: 'respaldo', equipo: 'switch', nombre: 'Switch 3560-CX', fase: 'en_curso', antes: null, despues: null, detalle: '', inicio: new Date().toISOString(), fin: null, duraS: 30, paso: 'leyendo', quien: 'automático', ...c });
const caja = (p: Page, f = '') => p.locator(`.curso .caja${f}`);

test('de principio a fin: mandando, paso, cómo quedó y cuánto tardó, en las dos pantallas; el lector oye cada fase una vez', async ({ page, casa, context }) => {
  await casa.sim({ silencio: true, dura: 5000 });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  const otra = await context.newPage();
  await otra.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await ir(otra, casa, '/operacion');
  await otra.waitForTimeout(600);
  await page.evaluate(() => { const s = document.querySelector('.curso + [role=status]')!; (window as any).oyo = []; new MutationObserver(() => { const t = s.textContent!.trim(); if (t && (window as any).oyo.at(-1) !== t) (window as any).oyo.push(t); }).observe(s, { subtree: true, childList: true, characterData: true }); });
  await page.route('**/api/v1/acciones', async (r) => { if (r.request().method() === 'POST') await new Promise((ok) => setTimeout(ok, 900)); await r.fallback(); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar enlace');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar enlace' }).click();
  await expect(d.getByRole('button', { name: 'Mandando…' })).toBeDisabled();
  await expect(caja(page)).toContainText('Reiniciar enlace en Gi0/9');
  await expect(caja(page)).toContainText('Mandando…');
  await expect(d).toHaveCount(0);
  for (const p of [page, otra]) {
    await expect(caja(p, '.en_curso')).toContainText(/Esperando unos segundos · Van \d s de unos 65/);
    await expect(caja(p, '.en_curso')).not.toContainText('La mandó'); // la mandó quien la ve
  }
  await expect(caja(page, '.en_curso').locator('.raya')).toBeVisible();
  for (const p of [page, otra]) {
    await expect(caja(p, '.hecha')).toContainText(/Reiniciar enlace en Gi0\/9.*reiniciado: arriba · \d s.*Listo: ya puedes mandar otra\./, { timeout: 9000 });
    await expect(p.locator('.avisos .aviso')).toHaveCount(0); // lo dice la franja, no un aviso aparte
  }
  await espera(page, 'Reiniciar enlace', true);
  await expect(caja(page)).toHaveCount(0, { timeout: 9000 });
  const oyo: string[] = await page.evaluate(() => (window as any).oyo);
  expect(oyo.length).toBeLessThanOrEqual(8); // mandando, principio, cuatro pasos y final
  expect(oyo.filter((t) => /Van \d/.test(t))).toEqual([]);
  expect(oyo.at(-1)).toContain('Listo: ya puedes mandar otra.');
});

test('quien abre a media acción la ve, con el paso, lo que lleva y quién la mandó; y no puede pedir otra', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/casa', async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), accion: accion({ paso: 'esperando_enlace' }) } }));
  await page.route(`**/api/v1/acciones/${PID}`, (r) => r.fulfill({ json: accion({ paso: 'esperando_enlace' }) }));
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await expect(caja(page)).toContainText(/Reiniciar enlace en Gi0\/9.*Esperando que suba el enlace · Van 2\d s de unos 65.*La mandó otra/);
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await espera(page, 'Reiniciar enlace', false);
});

test('falló: se queda hasta cerrarla, dice por qué y deja mandar otra; un paso desconocido no rompe', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'accion', datos: accion({ paso: 'bailando' }) });
  await expect(caja(page, '.en_curso')).toContainText('Van 20 s de unos 65');
  await casa.sim({ evento: 'accion', datos: accion({ fase: 'fallo', detalle: 'el enlace no subió', fin: new Date().toISOString() }) });
  await expect(caja(page, '.fallo')).toContainText(/Falló: el enlace no subió · 2\d s.*Ya puedes mandar otra\./);
  await page.waitForTimeout(8000);
  await expect(caja(page, '.fallo')).toBeVisible();
  await casa.sim({ evento: 'accion', datos: accion() }); // repetido al reanudar: ya acabó
  await caja(page, '.fallo').getByRole('button', { name: 'Quitar' }).click();
  await expect(caja(page)).toHaveCount(0);
});

test('tarda más de lo normal: lo dice y la barra no se llena', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'accion', datos: accion({ inicio: new Date(Date.now() - 80e3).toISOString() }) });
  await expect(caja(page)).toContainText('tarda más de lo normal');
  expect(await caja(page).locator('.raya b').evaluate((e) => new DOMMatrix(getComputedStyle(e).transform).a)).toBeLessThan(0.98);
});

test('tareas: no bloquean el switch; si el resumen ya no las trae, no se supo cómo acabaron; las viejas no son noticia', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'tarea', datos: tarea() });
  await expect(caja(page)).toContainText(/Respaldo: Switch 3560-CX.*Leyendo · Van \d s de unos 30.*Automática/);
  await espera(page, 'Reiniciar enlace', true);
  await casa.sim({ resumen: true }); // recién empezada: ese resumen pudo armarse antes
  await page.waitForTimeout(600);
  await expect(caja(page, '.en_curso')).toBeVisible();
  await page.waitForTimeout(5000);
  await casa.sim({ resumen: true });
  await expect(caja(page, '.fallo')).toContainText('No se supo cómo terminó');
  await casa.sim({ evento: 'tarea', datos: tarea({ id: uid(903), fase: 'hecha', detalle: 'guardado', inicio: new Date(Date.now() - 700e3).toISOString(), fin: new Date(Date.now() - 600e3).toISOString() }) });
  await page.waitForTimeout(500);
  await expect(caja(page)).toHaveCount(1);
});

for (const idioma of ['es', 'en']) test(`${idioma}: una falla y, pegado, un resumen que ya no la trae: se enseña la falla`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'tarea', datos: tarea() });
  await page.waitForTimeout(5500);
  await casa.sim({ evento: 'tarea', datos: tarea({ fase: 'fallo', detalle: 'el equipo no contestó', fin: new Date().toISOString() }), resumen: true });
  await expect(caja(page, '.fallo')).toContainText('el equipo no contestó');
  await page.waitForTimeout(1500);
  await expect(caja(page, '.fallo')).toContainText('el equipo no contestó');
});

test('inglés con el catálogo lento: la falla espera su texto y ningún resumen la pierde', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'tarea', datos: tarea() });
  await page.waitForTimeout(5500);
  await page.route('**/*.js', async (r) => { await new Promise((ok) => setTimeout(ok, 2500)); await r.continue(); });
  await casa.sim({ evento: 'tarea', datos: tarea({ fase: 'fallo', detalle: 'la impresora no contestó', fin: new Date().toISOString(), textos: { detalle: { clave: 'error.no_hay_tal', datos: {} } } }), resumen: true });
  await page.evaluate(() => { (window as any).vio = []; new MutationObserver(() => (window as any).vio.push(document.querySelector('.curso')!.textContent)).observe(document.querySelector('.curso')!, { subtree: true, childList: true, characterData: true }); });
  await expect(caja(page, '.fallo')).toContainText('la impresora no contestó', { timeout: 8000 });
  expect((await page.evaluate(() => (window as any).vio as string[])).filter((t) => t.includes('known how it ended'))).toEqual([]);
});

test('más de 300 s: dice que no se supo, y si llega su final verdadero, manda', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'tarea', datos: tarea({ inicio: new Date(Date.now() - 310e3).toISOString() }) });
  await expect(caja(page, '.fallo')).toContainText('No se supo cómo terminó');
  await casa.sim({ resumen: { tareas: [tarea({ inicio: new Date(Date.now() - 310e3).toISOString() })] } });
  await page.waitForTimeout(1500);
  await expect(caja(page, '.fallo')).toContainText('No se supo cómo terminó'); // no va y viene
  await casa.sim({ evento: 'tarea', datos: tarea({ fase: 'hecha', detalle: 'guardado 20261129-180012', inicio: new Date(Date.now() - 310e3).toISOString(), fin: new Date().toISOString() }) });
  await expect(caja(page, '.hecha')).toContainText('guardado 20261129-180012');
  await expect(caja(page)).toHaveCount(1);
});

test('lo ajeno no borra mi «Mandando…»; Esc con el envío en vuelo no libera los menús ni toca otro diálogo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.route('**/api/v1/acciones', async (r) => { if (r.request().method() === 'POST') { await new Promise((ok) => setTimeout(ok, 4000)); await r.fulfill({ status: 401, json: { codigo: 'pin', mensaje: 'Ese PIN no es', idPeticion: '-' } }); } else await r.fallback(); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar enlace');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Reiniciar enlace' }).click();
  await casa.sim({ evento: 'tarea', datos: tarea() });
  await expect(caja(page)).toHaveCount(2);
  await expect(caja(page).first()).toContainText(/Reiniciar enlace en Gi0\/9.*Mandando…/);
  await page.keyboard.press('Escape');
  await expect(d).toHaveCount(0);
  await espera(page, 'Reiniciar enlace', false);
  await expect(page.getByText('Espera a que termine: Reiniciar enlace en Gi0/9.')).toBeVisible();
  await expect(page.locator('.avisos .aviso')).toContainText('Ese PIN no es', { timeout: 6000 }); // el diálogo ya no está: se dice aparte
  await espera(page, 'Reiniciar enlace', true);
});

test('un diálogo abierto mientras contesta el primero conserva lo escrito', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  let n = 0;
  await page.route('**/api/v1/respaldos/switch/*', async (r) => { if (r.request().method() !== 'DELETE') return r.fallback(); n++; await new Promise((ok) => setTimeout(ok, 2000)); await r.fulfill({ status: 204 }); });
  const borrar = page.locator('tbody').first().getByRole('button', { name: /Borrar/ });
  await borrar.nth(0).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Borrar' }).click();
  await page.keyboard.press('Escape');
  await expect(d).toHaveCount(0);
  await borrar.nth(1).click();
  await expect(d.getByRole('button', { name: 'Borrar' })).toBeVisible();
  await d.getByLabel('PIN').fill('5678');
  await page.waitForTimeout(2500);
  expect(n).toBe(1);
  await expect(d).toBeVisible();
  await expect(d.getByLabel('PIN')).toHaveValue('5678');
});

test('el final antes que la respuesta: el resultado del cable se abre igual', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 300 });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.route('**/api/v1/acciones', async (r) => { if (r.request().method() !== 'POST') return r.fallback(); const x = await r.fetch(); await new Promise((ok) => setTimeout(ok, 2500)); await r.fulfill({ response: x }); });
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar(page, 'Configs', 'Probar cable');
  const d = page.getByRole('dialog');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Probar cable' }).click();
  await expect(page.getByRole('dialog', { name: 'Prueba de cable: Gi0/9' }).getByRole('listitem')).toHaveCount(4, { timeout: 8000 });
});

test('respaldo y luz: principio y final en la franja; una falla se dice una vez', async ({ page, casa, context }) => {
  await casa.sim({ silencio: true, duraTarea: 2500 });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  const otra = await context.newPage();
  await otra.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await ir(otra, casa, '/operacion/respaldos');
  const antes = await otra.locator('tbody tr').count();
  await page.getByRole('button', { name: 'Tomar respaldo' }).first().click();
  for (const p of [page, otra]) await expect(caja(p, '.en_curso')).toContainText(/Respaldo: .*Leyendo/);
  for (const p of [page, otra]) await expect(caja(p, '.hecha')).toContainText('guardado 20261129-180000', { timeout: 6000 });
  await expect(otra.locator('tbody tr')).toHaveCount(antes + 1); // y la lista de la otra pantalla se puso al día
  await ir(page, casa, '/equipos/aparatos');
  await casa.sim({ duraTarea: 200, tareaMal: 'la impresora no aceptó el cambio de luz' });
  await page.getByRole('button', { name: /la luz/ }).click();
  await expect(caja(page, '.fallo')).toContainText('Falló: la impresora no aceptó el cambio de luz');
  await page.waitForTimeout(600);
  await expect(page.locator('.avisos .aviso')).toHaveCount(0);
});

test('reloj distinto: lo que lleva sale del reloj del servidor', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  const lejos = Date.now() + 3600e3;
  await casa.sim({ evento: 'latido', datos: { cuando: new Date(lejos).toISOString() } });
  await casa.sim({ evento: 'accion', datos: accion({ inicio: new Date(lejos - 12e3).toISOString() }) });
  await expect(caja(page)).toContainText(/Van 1[2-4] s de unos 65/);
});

test('sin movimiento no hay barra; en teléfono cabe, en inglés y sin taparse con un aviso', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 640 });
  await entrar(page, casa, 'admin', { idioma: 'en', reducirMovimiento: true });
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  await casa.sim({ evento: 'accion', datos: accion({ accion: 'probar_cable', paso: 'esperando_enlace' }) });
  await casa.sim({ evento: 'tarea', datos: tarea() });
  await expect(caja(page).first()).toContainText(/Test cable on Gi0\/9.*Waiting for the link to come up · 2\d s of about 65.*Sent by otra/);
  await expect(caja(page).nth(1)).toContainText(/Backup: Switch 3560-CX.*Reading/);
  await expect(page.locator('.raya').first()).toBeHidden();
  for (const b of await Promise.all([0, 1].map((i) => caja(page).nth(i).boundingBox()))) { expect(b!.x).toBeGreaterThanOrEqual(0); expect(b!.x + b!.width).toBeLessThanOrEqual(360); }
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  const alto = (await page.locator('.curso').boundingBox())!;
  const aviso = await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector('.avisos')!).bottom));
  expect(640 - aviso).toBeLessThanOrEqual(alto.y);
});

test('la pared la enseña sin botones y lo que falló se quita solo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.clock.install();
  await entrar(page, casa);
  await ir(page, casa, '/pared');
  await page.clock.runFor(2000);
  await casa.sim({ evento: 'accion', datos: accion({ fase: 'fallo', detalle: 'el enlace no subió', fin: new Date().toISOString() }) });
  await expect(caja(page, '.fallo')).toContainText('Falló: el enlace no subió');
  await expect(caja(page)).not.toContainText('Ya puedes');
  await expect(caja(page).getByRole('button')).toHaveCount(0);
  await page.clock.runFor(31_000);
  await expect(caja(page)).toHaveCount(0);
});
