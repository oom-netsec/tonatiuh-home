// Wave 2 pieces that do not depend on contract 1.7 (docs/propuestas/ola-2-interfaz.md).
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, type Home } from './base';

async function key(page: Page, home: Home, language = 'es') {
  await login(page, home, 'admin', { language });
  await go(page, home, '/settings/wall');
  await page.locator('form input').fill('Cocina');
  await page.locator('form button').click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.locator('.dialog-footer button').last().click();
  await expect(d.locator('pre')).toContainText('#key=');
  return d;
}

test('copiar con un toque deja el texto exacto y lo dice', async ({ page, home, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const d = await key(page, home);
  await d.getByRole('button', { name: 'Copiar' }).click();
  await expect(d.getByRole('status')).toHaveText('Copiado.');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(await d.locator('pre').textContent());
});

for (const language of ['es', 'en']) test(`${language}: sin portapapeles queda seleccionado y dice qué hacer`, async ({ page, home }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  const d = await key(page, home, language);
  await d.getByRole('button', { name: language === 'es' ? 'Copiar' : 'Copy' }).click();
  await expect(d.getByRole('status')).toContainText(language === 'es' ? 'Quedó seleccionado' : 'It is selected');
  expect(await page.evaluate(() => getSelection()!.toString())).toBe(await d.locator('pre').textContent());
});

test('los filtros viven en la dirección: se recargan, se comparten y uno inventado no rompe', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/changes');
  await expect(page.locator('tbody tr')).not.toHaveCount(0);
  const n = await page.locator('tbody tr').count();
  await page.getByLabel('Emisor').selectOption('switch');
  await page.getByLabel('Severidad').selectOption('3');
  await expect(page).toHaveURL(/sender=switch&severity=3/);
  await page.reload();
  await expect(page.getByLabel('Emisor')).toHaveValue('switch');
  await expect(page.getByLabel('Severidad')).toHaveValue('3');
  await expect(page.locator('tbody tr')).toHaveCount(1);
  await page.getByLabel('Severidad').selectOption('');
  await expect(page).toHaveURL(/changes\?sender=switch$/);
  await go(page, home, '/operations/changes?severity=99&sender=nadie%3Cb%3E');
  await expect(page.getByLabel('Severidad')).toHaveValue('');
  await expect(page.getByLabel('Emisor')).toHaveValue('nadie<b>');
  await expect(page.locator('tbody tr')).toHaveCount(0);
  await page.getByLabel('Emisor').selectOption('');
  await expect(page.locator('tbody tr')).toHaveCount(n);
});

const template = (port = 'Gi0/16', p = 'pc') => `/network/switch/template?port=${encodeURIComponent(port)}&template=${p}`;
/** Only what was read live is applied. */
const reads = async (p: Page) => { await p.getByRole('button', { name: 'Leer la de ahora' }).click(); await expect(p.getByText(/Leído del switch/)).toBeVisible(); await expect(p.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled(); };
const box = (p: Page, f = '') => p.locator(`.progress .box${f}`);

test('plantilla, de principio a fin: simulacro, aplicar, pegar, comprobar, prender de todos modos, deshacer', async ({ page, home, context }) => {
  test.setTimeout(90_000);
  await home.sim({ silence: true, lasts: 2000 });
  const sent: string[] = [];
  let read = 0;
  page.on('request', (r) => { if (/dryRun.*read=true/.test(r.url())) read++; });
  page.on('request', (r) => { if (r.method() !== 'GET' && /plan|acciones/.test(r.url())) sent.push(`${r.method()} ${new URL(r.url()).pathname}`); });
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0/16');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Para PC/ }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Plantilla en Gi0/16');
  await page.getByLabel('Descripción').fill('PC de la mesa');
  await page.getByLabel('VLAN').selectOption('20');
  const own = page.locator('table').first(), mine = page.locator('table').nth(1);
  await expect(own.locator('tr', { hasText: 'Descripción' })).toContainText('description Reserva');
  await expect(own.locator('tr', { hasText: 'Descripción' })).toContainText('description PC de la mesa');
  await expect(own.locator('tr', { hasText: 'VLAN' })).toContainText('switchport access vlan 20');
  await expect(own.locator('tr', { hasText: 'Prender el puerto' })).toContainText('Aparte y al final');
  await expect(mine.locator('tr', { hasText: 'Modo de acceso' })).toContainText('Puede venir de una regla general');
  await expect(page.locator('pre').first()).toHaveText(/^configure terminal\ninterface GigabitEthernet0\/16\nswitchport mode access\n[\s\S]*end$/);
  expect(await page.locator('pre').first().textContent()).not.toMatch(/write|copy run/);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.getByText('Para aplicar, primero «Leer la de ahora»')).toBeVisible();
  await reads(page);
  expect(sent).toEqual([]); // the dry run sends nothing
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d).toHaveCount(0);
  await expect(box(page, '.in_progress').last()).toContainText(/Para PC en Gi0\/16.*(Aplicando|Esperando que vuelva)/);
  await expect(box(page, '.done').filter({ hasText: 'Para PC' })).toContainText('listo; falta comprobar lo pegado y prender', { timeout: 8000 });
  const row = (t: string) => page.locator('tbody tr', { hasText: t });
  await expect(row('Descripción')).toContainText('quedó');
  await expect(row('Prender el puerto')).toContainText('pendiente');
  expect(read).toBe(1); // the plan advancing does not read the device again
  // Another screen, a viewer's: the same without buttons.
  const other = await (await context.browser()!.newContext()).newPage();
  await login(other, home, 'viewer');
  await go(other, home, template());
  await expect(other.locator('tbody tr', { hasText: 'Descripción' })).toContainText('quedó');
  await expect(other.getByRole('button', { name: /Comprobar|Prender|Deshacer|Aplicar|Leer la de ahora/ })).toHaveCount(0);
  await expect(other.getByRole('button', { name: /^Copiar/ }).first()).toBeVisible();
  // Verify: line by line; what is missing shows up again.
  await home.sim({ pasted: ['negotiate', 'portfast'] });
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(row('No negociar troncal')).toContainText('quedó');
  await expect(row('bpduguard')).toContainText('falta');
  await expect(row('Freno a tormentas')).toContainText('Hay: storm-control broadcast level 20.00');
  await expect(row('Modo de acceso')).toContainText('no se sabe');
  await expect(page.locator('pre').first()).not.toContainText('nonegotiate');
  await expect(other.locator('tbody tr', { hasText: 'bpduguard' })).toContainText('falta');
  await expect(page.getByText('Falta comprobar lo que se pega, o prender de todos modos')).toBeVisible();
  await page.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(d).toContainText('El puerto quedaría en servicio sin: ');
  await expect(d).toContainText('Protección contra lazos');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(box(page, '.in_progress').last()).toContainText(/Para PC en Gi0\/16/); // the same plan runs again
  await expect(row('Prender el puerto')).toContainText('quedó', { timeout: 8000 });
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d).toContainText('Lo que pegaste no lo toca');
  await expect(d).toContainText('Deshacer apaga el puerto'); // Tonatiuh turned it on
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(box(page, '.undone')).toContainText('se regresó todo', { timeout: 8000 });
  await other.context().close();
});

test('si algo no queda se deshace solo y se dice; si el puerto cambió, no aplica y vuelve a simular', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 1500, badPlan: true });
  await login(page, home);
  await go(page, home, template());
  await page.getByLabel('Descripción').fill('PC de la mesa');
  await expect(page.locator('tr', { hasText: 'description PC de la mesa' })).toBeVisible();
  const d = page.getByRole('dialog');
  await reads(page);
  // Between the dry run and the PIN, someone changed the port.
  await home.sim({ port: { port: 'Gi0/16', description: 'otra cosa' } });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('ya no está como en el simulacro');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.locator('tr', { hasText: 'description otra cosa' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await reads(page);
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(box(page, '.undone')).toContainText('se regresó todo', { timeout: 8000 });
  await page.waitForTimeout(7000);
  await expect(box(page, '.undone')).toBeVisible(); // stays until it is closed
});

test('lo que puede cortar la energía va con aviso fuerte y pide «Entiendo»; en un puerto prohibido no hay simulacro', async ({ page, home }) => {
  await home.sim({ silence: true });
  let dryRuns = 0;
  page.on('request', (r) => { if (r.url().includes('/dryRun')) dryRuns++; });
  await login(page, home);
  await go(page, home, template('Gi0/9'));
  await expect(page.locator('.notices-s .strong')).toContainText('Puede cortarle la energía');
  await reads(page);
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  dryRuns = 0;
  await go(page, home, template('Gi0/2'));
  await expect(page.getByText('En este puerto no se aplican plantillas')).toBeVisible();
  await page.waitForTimeout(700);
  expect(dryRuns).toBe(0);
  await go(page, home, template('Gi9/9'));
  await expect(page.getByText('Ese puerto no existe')).toBeVisible();
});

test('si todo es para pegar, también se aplica: queda anotado para comprobar; si ya está todo, no', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 800 });
  await login(page, home);
  await go(page, home, template('Gi0/16'));
  await expect(page.locator('table').first()).toBeVisible();
  await reads(page);
  await expect(page.getByText('Tonatiuh no cambia nada')).toBeVisible();
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(page.getByRole('button', { name: 'Comprobar' })).toBeEnabled({ timeout: 8000 });
  await home.sim({ pasted: ['mode', 'negotiate', 'storm', 'portfast', 'bpduguard'], port: { port: 'Gi0/13', description: 'mesa' } });
  await go(page, home, '/network/switch');
  await go(page, home, template('Gi0/13'));
  await reads(page);
  await expect(page.getByText('Ya está todo.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
});

test('el mismo plan vuelve a correr: cada corrida cuenta desde su inicio; lo viejo de la anterior no la revive', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(500);
  const t = (s: number) => new Date(Date.now() - s * 1000).toISOString(), p = { id: '0197a000-0000-7000-8000-000000000950', port: 'Gi0/9', template: 'pc', phase: 'in_progress', step: 'applying', line: null, lines: [], copy: [], reverse: [], neighbor: null, detail: '', start: t(20), end: null, durationS: 60, who: 'otra', can: [], cannot: [] };
  await home.sim({ event: 'plan', data: p });
  await expect(box(page, '.in_progress')).toContainText(/Para PC en Gi0\/9.*Aplicando · Van 2\d s de unos 60.*La mandó otra/);
  await home.sim({ event: 'plan', data: { ...p, step: null, phase: 'done', detail: 'falta prender', end: t(0) } });
  await expect(box(page, '.done')).toContainText('falta prender');
  await home.sim({ event: 'plan', data: p }); // repeated
  await page.waitForTimeout(400);
  await expect(box(page, '.in_progress')).toHaveCount(0);
  const q = { ...p, start: t(1), step: 'turningOn', line: 'on' };
  await home.sim({ event: 'plan', data: q });
  await expect(box(page, '.in_progress')).toContainText(/Prendiendo · Van [1-4] s/);
  await expect(box(page)).toHaveCount(1);
  await home.sim({ event: 'plan', data: { ...q, step: null, phase: 'failed', detail: 'mira el puerto', end: t(0) } });
  await expect(box(page, '.failed')).toContainText(/Falló: mira el puerto · [1-6] s/);
});

test('los 409 del núcleo se dicen y se vuelve a leer lo que se ofrece; un regreso que falló se puede reintentar', async ({ page, home }) => {
  await home.sim({ silence: true });
  const R = (id: string, doneBy: string, before: string | null, after: string, result: string) => ({ id, doneBy, what: id, command: after, before, after, result, read: null, when: new Date().toISOString() });
  let plan: any = { id: '0197a000-0000-7000-8000-000000000951', port: 'Gi0/16', template: 'pc', phase: 'done', lines: [R('poe', 'tonatiuh', 'power inline auto', 'power inline never', 'outcome'), R('mode', 'manual', null, 'switchport mode access', 'outcome'), { ...R('on', 'tonatiuh', 'shutdown', 'no shutdown', 'pending'), when: null }], copy: [], reverse: [], neighbor: null, detail: 'listo; falta comprobar lo pegado y prender', start: new Date().toISOString(), end: new Date().toISOString(), who: 'admin', can: ['check', 'on', 'undo'], cannot: [] };
  await page.route('**/ports/*/templates', async (r) => r.fulfill({ json: { templates: (await (await r.fetch()).json()).templates, last: plan } }));
  let failure: [string, string] = ['', ''], body: any;
  await page.route('**/network/plans/**', (r) => { if (r.request().method() === 'GET') return r.fulfill({ json: plan }); body = r.request().postDataJSON(); return r.fulfill({ status: 409, json: { code: failure[0], message: failure[1], requestId: '-' } }); });
  await login(page, home);
  await go(page, home, template());
  const d = page.getByRole('dialog');
  // What was verified expired: on rejection, the button turns into «de todos modos».
  failure = ['check_missing', 'Falta comprobar lo que se pega, o prender de todos modos'];
  await page.getByRole('button', { name: 'Prender el puerto' }).click();
  plan = { ...plan, can: ['check', 'undo'], cannot: [{ what: 'on', reason: failure[1], texts: { reason: { key: 'error.plan.missing_check', data: {} } } }] };
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Prender el puerto' }).click();
  await expect(d.getByRole('alert')).toContainText('Falta comprobar');
  expect(body.anyway).toBe(false);
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Prender de todos modos' })).toBeEnabled();
  // Undo moves power: «Entiendo»; and if what is behind changed, it says so and stops being offered.
  failure = ['change', 'El puerto cambió después'];
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d).toContainText('cambia la energía del puerto');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  plan = { ...plan, can: ['check'], cannot: [{ what: 'undo', reason: failure[1] }] };
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d.getByRole('alert')).toContainText('El puerto cambió después');
  expect(body.confirmed).toBe(true);
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Deshacer' })).toBeDisabled();
  await expect(page.getByText('El puerto cambió después')).toBeVisible();
  // Verify with something else running.
  failure = ['busy', 'Hay otra acción en curso'];
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(page.locator('.notices .warning')).toContainText('Hay otra acción en curso');
  // It could not be reverted: it is offered again.
  plan = { ...plan, phase: 'failed', detail: 'mira el puerto', can: ['undo'], cannot: [] };
  await go(page, home, template());
  await expect(page.getByText('mira el puerto')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Deshacer' })).toBeEnabled();
});

test('una fase del plan que esta versión no conoce pide atención, no dice «listo» ni se cae', async ({ page, home }) => {
  await home.sim({ silence: true });
  const plan = { id: '0197a000-0000-7000-8000-000000000952', port: 'Gi0/16', template: 'pc', phase: 'other_thing', lines: [], copy: [], reverse: [], neighbor: null, detail: 'se cortó a la mitad, revisa el puerto', start: new Date().toISOString(), end: new Date().toISOString(), who: 'admin', can: ['undo', 'algo_nuevo'], cannot: [] };
  await page.route('**/ports/*/templates', async (r) => r.fulfill({ json: { templates: (await (await r.fetch()).json()).templates, last: plan } }));
  await login(page, home);
  await go(page, home, template());
  await expect(page.locator('.phase')).toContainText('se cortó a la mitad');
  await expect(page.locator('.phase')).toHaveClass(/warning-t/);
  await home.sim({ event: 'plan', data: plan });
  await expect(box(page, '.attends')).toContainText('se cortó a la mitad');
  await page.waitForTimeout(7000);
  await expect(box(page, '.attends')).toBeVisible(); // stays until it is closed
});

test('se cortó a la mitad: pide revisarlo, no deja poner otro, y se regresa (con «Entiendo») o se da por bueno', async ({ page, home, context }) => {
  test.setTimeout(90_000);
  await home.sim({ silence: true, lasts: 4000 });
  await login(page, home);
  const d = page.getByRole('dialog');
  const applies = async (text: string) => {
    await page.getByLabel('Descripción').fill(text);
    await expect(page.locator('tr', { hasText: `description ${text}` })).toBeVisible();
    await reads(page);
    await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
    await d.getByLabel('PIN').fill('1234');
    await d.getByRole('button', { name: 'Aplicar' }).click();
    await expect(d).toHaveCount(0);
    await page.waitForTimeout(2600); // it has already written the description
    await home.sim({ cut_plan: true });
    await expect(page.locator('.phase')).toContainText('se cortó a la mitad: revisa el puerto');
  };
  await go(page, home, template());
  await applies('mesa uno');
  await expect(box(page, '.attends')).toContainText('se cortó a la mitad');
  await expect(page.locator('.phase')).toHaveAttribute('role', 'status');
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('no se sabe');
  for (const n of ['Otro simulacro', 'Comprobar', 'Deshacer', /^Prender/]) await expect(page.getByRole('button', { name: n })).toHaveCount(0);
  // A viewer sees it without being able to resolve it.
  const other = await (await context.browser()!.newContext()).newPage();
  await login(other, home, 'viewer', { language: 'en' });
  await go(other, home, template());
  await expect(other.locator('.phase')).toContainText('it was cut off halfway: check the port');
  await expect(other.getByRole('button', { name: /Revert|Accept/ })).toHaveCount(0);
  await other.context().close();
  await page.getByRole('button', { name: 'Regresar' }).click();
  await expect(d).toContainText('puede apagarlo o cambiar su energía');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(box(page, '.undone')).toContainText('se regresó todo', { timeout: 9000 });
  // Again, and now it is accepted: with its PIN, without touching the switch, and it allows setting another.
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  await applies('mesa dos');
  const far = await context.newPage();
  await far.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await go(far, home, '/operations');
  await far.waitForTimeout(600);
  await home.sim({ repeat_plan: true });
  await expect(box(far, '.attends')).toContainText('se cortó a la mitad');
  await page.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toContainText('No toca el switch');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  for (const p of [page, far]) await expect(box(p).filter({ hasText: 'se cortó' })).toHaveCount(0);
});

test('con un plan hecho y sin cerrar no se aplica otro: se dice qué falta, y dar por bueno lo libera', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 800 });
  await login(page, home);
  await go(page, home, template());
  await page.getByLabel('Descripción').fill('mesa uno');
  await expect(page.locator('tr', { hasText: 'description mesa uno' })).toBeVisible();
  await reads(page);
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(page.getByRole('button', { name: 'Dar por bueno' })).toBeVisible({ timeout: 8000 });
  await page.getByRole('button', { name: 'Otro simulacro' }).click();
  await expect(page.getByText('El plan anterior de este puerto sigue abierto')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await page.getByRole('button', { name: 'Ver lo aplicado' }).click();
  await page.getByRole('button', { name: 'Dar por bueno' }).click();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  await reads(page);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeEnabled();
});

test('un puerto con configuración que no se reconoce: dice cuál renglón, sin «Reintentar» ni «Aplicar»', async ({ page, home }) => {
  await home.sim({ silence: true, port: { port: 'Gi0/16', odd: 'ip access-group 10 in' } });
  await login(page, home);
  await go(page, home, template());
  await expect(page.locator('main').getByRole('alert')).toContainText('Puerto con configuración que no reconozco: ip access-group 10 in');
  await expect(page.locator('main').getByRole('button', { name: /Reintentar|Aplicar/ })).toHaveCount(0);
});

test('escribir y pedir enseguida «Leer la de ahora»: lo leído no lo pisa el simulacro que se iba a hacer', async ({ page, home }) => {
  await home.sim({ silence: true, taskLasts: 800 });
  await login(page, home);
  await go(page, home, template());
  await expect(page.locator('table').first()).toBeVisible();
  await page.getByLabel('Descripción').fill('mesa');
  await page.getByRole('button', { name: 'Leer la de ahora' }).click();
  await expect(page.getByText(/Leído del switch/)).toBeVisible();
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await page.waitForTimeout(600);
  await expect(page.getByText(/Leído del switch/)).toBeVisible();
});

test('escribir no le pide nada al equipo: después de escribir hay que volver a leer; si caducó, se dice', async ({ page, home }) => {
  await home.sim({ silence: true });
  const read: (string | null)[] = [];
  page.on('request', (r) => { if (r.url().includes('/dryRun')) read.push(new URL(r.url()).searchParams.get('read')); });
  await login(page, home);
  await go(page, home, template());
  await expect(page.locator('table').first()).toBeVisible();
  await reads(page);
  await page.getByLabel('Descripción').fill('mesa');
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.getByText('primero «Leer la de ahora»')).toBeVisible();
  expect(read).toEqual([null, 'true', null]);
  await reads(page);
  await home.sim({ noLive: true });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('hace falta el simulacro con la configuración leída ahora');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  expect(read.at(-1)).toBe(null);
});

test('lo escrito que no vale no se simula ni se aplica; el simulacro viejo no se puede aplicar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, template());
  await expect(page.locator('table').first()).toBeVisible();
  await page.getByLabel('Descripción').fill('mesa de ñandú');
  await expect(page.getByText('Escribe una descripción válida')).toBeVisible();
  await expect(page.getByLabel('Descripción')).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toHaveCount(0);
  await page.getByLabel('Descripción').fill('mesa');
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await reads(page);
  await page.route('**/dryRun?*', async (r) => { await new Promise((ok) => setTimeout(ok, 2500)); await r.continue(); });
  await page.getByLabel('Descripción').fill('mesa 2');
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.locator('tr', { hasText: 'description mesa 2' })).toBeVisible({ timeout: 6000 });
  await page.unroute('**/dryRun?*');
  await reads(page);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeEnabled();
});

test('auditoría: calificación, gravedad, renglón exacto, comando, lo que no se sabe; silenciar con motivo y quitarlo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/audit');
  await expect(page.locator('.largest')).toContainText('71');
  await expect(page.locator('dl')).toContainText('de 24');
  await expect(page.locator('.lines').first()).toContainText('118');
  await expect(page.locator('.lines').nth(1)).toContainText('‹hidden 3fa1›');
  await expect(page.getByText('Falta en «interface GigabitEthernet0/9».')).toBeVisible();
  await expect(page.getByText('Hace falta también la configuración de arranque')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Lo arregla la plantilla PC' })).toHaveAttribute('href', /port=Gi0%2F9&template=pc/);
  await page.getByText('Comando sugerido').nth(1).click();
  await expect(page.locator('details[open] pre')).toHaveText('line con 0\nexec-timeout 10 0');
  await page.getByRole('button', { name: /^Silenciar ?: Una sesión que nunca se cierra sola, line con 0/ }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Motivo').fill('  a ');
  await d.getByRole('button', { name: 'Silenciar' }).click();
  await expect(d.getByRole('alert')).toContainText('al menos 3');
  await d.getByLabel('Motivo').fill('está bajo llave');
  await d.getByRole('button', { name: 'Silenciar' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.getByText('2 silenciados')).toBeVisible();
  await page.getByText('2 silenciados').click();
  await expect(page.getByText(/Silenciado: está bajo llave \(admin/)).toBeVisible();
  await page.getByRole('button', { name: /^Dejar de silenciar ?: Una sesión/ }).click();
  await expect(page.getByText('1 silenciado', { exact: true })).toBeVisible();
  await login(page, home, 'viewer');
  await go(page, home, '/operations/audit');
  await expect(page.locator('.largest')).toContainText('71');
  await expect(page.getByRole('button', { name: /ilenciar/ })).toHaveCount(0);
});

test('auditoría sin calificación dice por qué; sin equipos, también', async ({ page, home }) => {
  let body: unknown = [];
  await page.route('**/api/v1/operations/audit', async (r) => r.fulfill({ json: body }));
  await login(page, home);
  await go(page, home, '/operations/audit');
  await expect(page.getByText('Todavía no hay un equipo con reglas.')).toBeVisible();
  body = [{ device: 'switch', name: 'Switch', backup: null, taken: null, rating: null, reason: 'Todavía no hay un respaldo', reviewed: 0, total: 24, pass: 0, findings: [], unknown: [] }];
  await go(page, home, '/operations/audit');
  await expect(page.locator('.largest')).toContainText('Todavía no hay un respaldo');
  await expect(page.getByText('Nada pendiente.')).toHaveCount(0);
});

test('línea de tiempo: por día, renglones, candidatos, intervalo, lo que no se sabe y lo ajeno aparte', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/changes');
  const li = (t: string) => page.locator('li', { hasText: t }).first();
  await expect(li('Reiniciar enlace en Gi0/9')).toContainText('admin, desde 192.0.2.60');
  await expect(page.getByText('Se renombró un equipo')).toHaveCount(0); // inventory and effects, turned off
  await li('Para PC en Gi0/13').locator('summary').click();
  await expect(li('Para PC en Gi0/13').locator('.r.change')).toContainText('description mesa');
  await expect(li('Para PC en Gi0/13').locator('.r.add')).toContainText('bpduguard');
  await expect(li('Para PC en Gi0/13').getByRole('link', { name: 'Comparar completos' })).toHaveAttribute('href', '/operations/backups?device=switch&a=20261122-120004&b=20261129-120003');
  const r = li('Cambió Gi0/6');
  await expect(r.locator('summary')).toContainText('pudo ser admin o alguien, sin nombre');
  await expect(r.locator('time')).toHaveText(/\d+ \w+ a \d+ \w+/);
  await r.locator('summary').click();
  await expect(r).toContainText('alguien, sin nombre');
  await expect(r).toContainText('no se sabe quién: Hubo varios en ese lapso');
  await expect(r).toContainText('Hay más renglones');
  await expect(li('admin tocó la configuración')).toContainText('Se tocó y quedó igual');
  await page.getByLabel('Ver también inventario y efectos').check();
  await expect(page.getByText('Se renombró un equipo')).toBeVisible();
  await expect(page).toHaveURL(/others=yes/);
  await page.getByRole('button', { name: 'Cargar más' }).click();
  await expect(page.getByText(/Antes del .* no hay con qué comparar/)).toBeVisible();
});

test('línea de tiempo: los filtros van al servidor y a la dirección; lo nuevo se ofrece sin mover lo que se lee', async ({ page, home }) => {
  await home.sim({ silence: true });
  const requested: URLSearchParams[] = [];
  page.on('request', (r) => { if (r.url().includes('timeline')) requested.push(new URL(r.url()).searchParams); });
  await login(page, home);
  await go(page, home, '/operations/changes?device=switch&type=plan&q=Gi0%2F13&since=2026-01-02&until=2026-01-03&type2=x');
  await page.waitForTimeout(500);
  expect(Object.fromEntries(requested[0]!)).toMatchObject({ device: 'switch', type: 'plan', q: 'Gi0/13', since: new Date('2026-01-02T00:00:00Z').toISOString(), until: new Date(new Date('2026-01-04T00:00:00Z').getTime() - 1).toISOString() });
  await expect(page.getByText('Ningún cambio con esos filtros.')).toBeVisible();
  await page.getByRole('button', { name: 'Quitar filtros' }).click();
  await expect(page).toHaveURL(/changes\?type2=x$/);
  await expect(page.locator('summary').first()).toBeVisible();
  await page.getByLabel('Texto').pressSequentially('guardó', { delay: 30 });
  await expect(page.locator('time')).toHaveCount(1);
  expect(requested.filter((p) => p.get('q')?.startsWith('gu')).length).toBe(1); // it waits until typing is finished
  const before = requested.length;
  await home.sim({ event: 'inventory', data: { object: 'line', id: 'line', revision: 1 } });
  const fresh = page.getByRole('button', { name: 'Hay cambios nuevos: ver' });
  await expect(fresh).toBeVisible();
  expect(requested.length).toBe(before);
  await fresh.click();
  await expect(fresh).toHaveCount(0);
  expect(requested.length).toBe(before + 1);
  await go(page, home, '/operations/changes?device=inventado&type=odd&since=ayer');
  await expect(page.getByLabel('Equipo')).toHaveValue('');
  await expect(page.locator('summary').first()).toBeVisible();
});

for (const language of ['es', 'en']) test(`${language}: las tres caben en 360 px y pasan AA`, async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 740 });
  await login(page, home, 'admin', { language, reduceMotion: true });
  for (const path of [template('Gi0/9'), template('Gi0/16', 'ap'), '/operations/audit', '/operations/changes']) {
    await go(page, home, path);
    await page.waitForTimeout(900);
    for (const s of await page.locator('main summary').all().then((l) => l.slice(0, 6))) await s.click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${path} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  }
});
