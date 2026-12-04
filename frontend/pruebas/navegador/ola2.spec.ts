// Piezas de la ola 2 que no dependen del contrato 1.7 (docs/propuestas/ola-2-interfaz.md).
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, type Casa } from './base';

async function llave(page: Page, casa: Casa, idioma = 'es') {
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/ajustes/pared');
  await page.locator('form input').fill('Cocina');
  await page.locator('form button').click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.locator('.pie-dialogo button').last().click();
  await expect(d.locator('pre')).toContainText('#llave=');
  return d;
}

test('copiar con un toque deja el texto exacto y lo dice', async ({ page, casa, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const d = await llave(page, casa);
  await d.getByRole('button', { name: 'Copiar' }).click();
  await expect(d.getByRole('status')).toHaveText('Copiado.');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(await d.locator('pre').textContent());
});

for (const idioma of ['es', 'en']) test(`${idioma}: sin portapapeles queda seleccionado y dice qué hacer`, async ({ page, casa }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  const d = await llave(page, casa, idioma);
  await d.getByRole('button', { name: idioma === 'es' ? 'Copiar' : 'Copy' }).click();
  await expect(d.getByRole('status')).toContainText(idioma === 'es' ? 'Quedó seleccionado' : 'It is selected');
  expect(await page.evaluate(() => getSelection()!.toString())).toBe(await d.locator('pre').textContent());
});

test('los filtros viven en la dirección: se recargan, se comparten y uno inventado no rompe', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/cambios');
  await expect(page.locator('tbody tr')).not.toHaveCount(0);
  const n = await page.locator('tbody tr').count();
  await page.getByLabel('Emisor').selectOption('switch');
  await page.getByLabel('Severidad').selectOption('3');
  await expect(page).toHaveURL(/emisor=switch&severidad=3/);
  await page.reload();
  await expect(page.getByLabel('Emisor')).toHaveValue('switch');
  await expect(page.getByLabel('Severidad')).toHaveValue('3');
  await expect(page.locator('tbody tr')).toHaveCount(1);
  await page.getByLabel('Severidad').selectOption('');
  await expect(page).toHaveURL(/cambios\?emisor=switch$/);
  await ir(page, casa, '/operacion/cambios?severidad=99&emisor=nadie%3Cb%3E');
  await expect(page.getByLabel('Severidad')).toHaveValue('');
  await expect(page.getByLabel('Emisor')).toHaveValue('nadie<b>');
  await expect(page.locator('tbody tr')).toHaveCount(0);
  await page.getByLabel('Emisor').selectOption('');
  await expect(page.locator('tbody tr')).toHaveCount(n);
});

const plantilla = (puerto = 'Gi0/16', p = 'pc') => `/red/switch/plantilla?puerto=${encodeURIComponent(puerto)}&plantilla=${p}`;
/** Solo se aplica lo leído en vivo. */
const lee = async (p: Page) => { await p.getByRole('button', { name: 'Leer la de ahora' }).click(); await expect(p.getByText(/Leído del switch/)).toBeVisible(); await expect(p.getByRole('button', { name: 'Leer la de ahora' })).toBeEnabled(); };
const caja = (p: Page, f = '') => p.locator(`.curso .caja${f}`);

test('plantilla, de principio a fin: simulacro, aplicar, pegar, comprobar, prender de todos modos, deshacer', async ({ page, casa, context }) => {
  test.setTimeout(90_000);
  await casa.sim({ silencio: true, dura: 2000 });
  const mandados: string[] = [];
  let leidas = 0;
  page.on('request', (r) => { if (/simulacro.*leer=true/.test(r.url())) leidas++; });
  page.on('request', (r) => { if (r.method() !== 'GET' && /plan|acciones/.test(r.url())) mandados.push(`${r.method()} ${new URL(r.url()).pathname}`); });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch?puerto=Gi0/16');
  await page.getByRole('button', { name: 'Configs' }).click();
  await page.getByRole('menuitem', { name: /^Para PC/ }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Plantilla en Gi0/16');
  await page.getByLabel('Descripción').fill('PC de la mesa');
  await page.getByLabel('VLAN').selectOption('20');
  const suyo = page.locator('table').first(), mio = page.locator('table').nth(1);
  await expect(suyo.locator('tr', { hasText: 'Descripción' })).toContainText('description Reserva');
  await expect(suyo.locator('tr', { hasText: 'Descripción' })).toContainText('description PC de la mesa');
  await expect(suyo.locator('tr', { hasText: 'VLAN' })).toContainText('switchport access vlan 20');
  await expect(suyo.locator('tr', { hasText: 'Prender el puerto' })).toContainText('Aparte y al final');
  await expect(mio.locator('tr', { hasText: 'Modo de acceso' })).toContainText('Puede venir de una regla general');
  await expect(page.locator('pre').first()).toHaveText(/^configure terminal\ninterface GigabitEthernet0\/16\nswitchport mode access\n[\s\S]*end$/);
  expect(await page.locator('pre').first().textContent()).not.toMatch(/write|copy run/);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.getByText('Para aplicar, primero «Leer la de ahora»')).toBeVisible();
  await lee(page);
  expect(mandados).toEqual([]); // el simulacro no manda nada
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d).toHaveCount(0);
  await expect(caja(page, '.en_curso').last()).toContainText(/Para PC en Gi0\/16.*(Aplicando|Esperando que vuelva)/);
  await expect(caja(page, '.hecha').filter({ hasText: 'Para PC' })).toContainText('listo; falta comprobar lo pegado y prender', { timeout: 8000 });
  const fila = (t: string) => page.locator('tbody tr', { hasText: t });
  await expect(fila('Descripción')).toContainText('quedó');
  await expect(fila('Prender el puerto')).toContainText('pendiente');
  expect(leidas).toBe(1); // que avance el plan no vuelve a leer el equipo
  // Otra pantalla, de lector: lo mismo sin botones.
  const otro = await (await context.browser()!.newContext()).newPage();
  await entrar(otro, casa, 'lector');
  await ir(otro, casa, plantilla());
  await expect(otro.locator('tbody tr', { hasText: 'Descripción' })).toContainText('quedó');
  await expect(otro.getByRole('button', { name: /Comprobar|Prender|Deshacer|Aplicar|Leer la de ahora/ })).toHaveCount(0);
  await expect(otro.getByRole('button', { name: /^Copiar/ }).first()).toBeVisible();
  // Comprobar: renglón por renglón; lo que falta vuelve a salir.
  await casa.sim({ pegado: ['negociar', 'portfast'] });
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(fila('No negociar troncal')).toContainText('quedó');
  await expect(fila('bpduguard')).toContainText('falta');
  await expect(fila('Freno a tormentas')).toContainText('Hay: storm-control broadcast level 20.00');
  await expect(fila('Modo de acceso')).toContainText('no se sabe');
  await expect(page.locator('pre').first()).not.toContainText('nonegotiate');
  await expect(otro.locator('tbody tr', { hasText: 'bpduguard' })).toContainText('falta');
  await expect(page.getByText('Falta comprobar lo que se pega, o prender de todos modos')).toBeVisible();
  await page.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(d).toContainText('El puerto quedaría en servicio sin: ');
  await expect(d).toContainText('Protección contra lazos');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Prender de todos modos' }).click();
  await expect(caja(page, '.en_curso').last()).toContainText(/Para PC en Gi0\/16/); // el mismo plan vuelve a correr
  await expect(fila('Prender el puerto')).toContainText('quedó', { timeout: 8000 });
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d).toContainText('Lo que pegaste no lo toca');
  await expect(d).toContainText('Deshacer apaga el puerto'); // Tonatiuh lo prendió
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(caja(page, '.deshecha')).toContainText('se regresó todo', { timeout: 8000 });
  await otro.context().close();
});

test('si algo no queda se deshace solo y se dice; si el puerto cambió, no aplica y vuelve a simular', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 1500, planMal: true });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await page.getByLabel('Descripción').fill('PC de la mesa');
  await expect(page.locator('tr', { hasText: 'description PC de la mesa' })).toBeVisible();
  const d = page.getByRole('dialog');
  await lee(page);
  // Entre el simulacro y el PIN, alguien cambió el puerto.
  await casa.sim({ puerto: { puerto: 'Gi0/16', descripcion: 'otra cosa' } });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('ya no está como en el simulacro');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.locator('tr', { hasText: 'description otra cosa' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await lee(page);
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(caja(page, '.deshecha')).toContainText('se regresó todo', { timeout: 8000 });
  await page.waitForTimeout(7000);
  await expect(caja(page, '.deshecha')).toBeVisible(); // se queda hasta cerrarla
});

test('lo que puede cortar la energía va con aviso fuerte y pide «Entiendo»; en un puerto prohibido no hay simulacro', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let simulacros = 0;
  page.on('request', (r) => { if (r.url().includes('/simulacro')) simulacros++; });
  await entrar(page, casa);
  await ir(page, casa, plantilla('Gi0/9'));
  await expect(page.locator('.avisos-s .fuerte')).toContainText('Puede cortarle la energía');
  await lee(page);
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  simulacros = 0;
  await ir(page, casa, plantilla('Gi0/3'));
  await expect(page.getByText('En este puerto no se aplican plantillas')).toBeVisible();
  await page.waitForTimeout(700);
  expect(simulacros).toBe(0);
  await ir(page, casa, plantilla('Gi9/9'));
  await expect(page.getByText('Ese puerto no existe')).toBeVisible();
});

test('si todo es para pegar, también se aplica: queda anotado para comprobar; si ya está todo, no', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 800 });
  await entrar(page, casa);
  await ir(page, casa, plantilla('Gi0/16'));
  await expect(page.locator('table').first()).toBeVisible();
  await lee(page);
  await expect(page.getByText('Tonatiuh no cambia nada')).toBeVisible();
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(page.getByRole('button', { name: 'Comprobar' })).toBeEnabled({ timeout: 8000 });
  await casa.sim({ pegado: ['modo', 'negociar', 'tormenta', 'portfast', 'bpduguard'], puerto: { puerto: 'Gi0/13', descripcion: 'mesa' } });
  await ir(page, casa, '/red/switch');
  await ir(page, casa, plantilla('Gi0/13'));
  await lee(page);
  await expect(page.getByText('Ya está todo.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
});

test('el mismo plan vuelve a correr: cada corrida cuenta desde su inicio; lo viejo de la anterior no la revive', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(500);
  const t = (s: number) => new Date(Date.now() - s * 1000).toISOString(), p = { id: '0197a000-0000-7000-8000-000000000950', puerto: 'Gi0/9', plantilla: 'pc', fase: 'en_curso', paso: 'aplicando', renglon: null, renglones: [], copiar: [], inverso: [], vecino: null, detalle: '', inicio: t(20), fin: null, duraS: 60, quien: 'otra', puede: [], noPuede: [] };
  await casa.sim({ evento: 'plan', datos: p });
  await expect(caja(page, '.en_curso')).toContainText(/Para PC en Gi0\/9.*Aplicando · Van 2\d s de unos 60.*La mandó otra/);
  await casa.sim({ evento: 'plan', datos: { ...p, paso: null, fase: 'hecha', detalle: 'falta prender', fin: t(0) } });
  await expect(caja(page, '.hecha')).toContainText('falta prender');
  await casa.sim({ evento: 'plan', datos: p }); // repetido
  await page.waitForTimeout(400);
  await expect(caja(page, '.en_curso')).toHaveCount(0);
  const q = { ...p, inicio: t(1), paso: 'prendiendo', renglon: 'prender' };
  await casa.sim({ evento: 'plan', datos: q });
  await expect(caja(page, '.en_curso')).toContainText(/Prendiendo · Van [1-4] s/);
  await expect(caja(page)).toHaveCount(1);
  await casa.sim({ evento: 'plan', datos: { ...q, paso: null, fase: 'fallo', detalle: 'mira el puerto', fin: t(0) } });
  await expect(caja(page, '.fallo')).toContainText(/Falló: mira el puerto · [1-6] s/);
});

test('los 409 del núcleo se dicen y se vuelve a leer lo que se ofrece; un regreso que falló se puede reintentar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const R = (id: string, hace: string, antes: string | null, despues: string, resultado: string) => ({ id, hace, que: id, comando: despues, antes, despues, resultado, leido: null, cuando: new Date().toISOString() });
  let plan: any = { id: '0197a000-0000-7000-8000-000000000951', puerto: 'Gi0/16', plantilla: 'pc', fase: 'hecha', renglones: [R('poe', 'tonatiuh', 'power inline auto', 'power inline never', 'quedo'), R('modo', 'a_mano', null, 'switchport mode access', 'quedo'), { ...R('prender', 'tonatiuh', 'shutdown', 'no shutdown', 'pendiente'), cuando: null }], copiar: [], inverso: [], vecino: null, detalle: 'listo; falta comprobar lo pegado y prender', inicio: new Date().toISOString(), fin: new Date().toISOString(), quien: 'admin', puede: ['comprobar', 'prender', 'deshacer'], noPuede: [] };
  await page.route('**/puertos/*/plantillas', async (r) => r.fulfill({ json: { plantillas: (await (await r.fetch()).json()).plantillas, ultima: plan } }));
  let falla: [string, string] = ['', ''], cuerpo: any;
  await page.route('**/red/planes/**', (r) => { if (r.request().method() === 'GET') return r.fulfill({ json: plan }); cuerpo = r.request().postDataJSON(); return r.fulfill({ status: 409, json: { codigo: falla[0], mensaje: falla[1], idPeticion: '-' } }); });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  const d = page.getByRole('dialog');
  // Lo comprobado caducó: al rechazarlo, el botón pasa a «de todos modos».
  falla = ['falta_comprobar', 'Falta comprobar lo que se pega, o prender de todos modos'];
  await page.getByRole('button', { name: 'Prender el puerto' }).click();
  plan = { ...plan, puede: ['comprobar', 'deshacer'], noPuede: [{ que: 'prender', motivo: falla[1], textos: { motivo: { clave: 'error.plan.falta_comprobar', datos: {} } } }] };
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Prender el puerto' }).click();
  await expect(d.getByRole('alert')).toContainText('Falta comprobar');
  expect(cuerpo.deTodosModos).toBe(false);
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Prender de todos modos' })).toBeEnabled();
  // Deshacer mueve la energía: «Entiendo»; y si cambió lo de detrás, lo dice y deja de ofrecerse.
  falla = ['cambio', 'El puerto cambió después'];
  await page.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d).toContainText('cambia la energía del puerto');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  plan = { ...plan, puede: ['comprobar'], noPuede: [{ que: 'deshacer', motivo: falla[1] }] };
  await d.getByRole('button', { name: 'Deshacer' }).click();
  await expect(d.getByRole('alert')).toContainText('El puerto cambió después');
  expect(cuerpo.confirmado).toBe(true);
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Deshacer' })).toBeDisabled();
  await expect(page.getByText('El puerto cambió después')).toBeVisible();
  // Comprobar con otra cosa corriendo.
  falla = ['ocupado', 'Hay otra acción en curso'];
  await page.getByRole('button', { name: 'Comprobar' }).click();
  await expect(page.locator('.avisos .aviso')).toContainText('Hay otra acción en curso');
  // No se pudo regresar: se ofrece otra vez.
  plan = { ...plan, fase: 'fallo', detalle: 'mira el puerto', puede: ['deshacer'], noPuede: [] };
  await ir(page, casa, plantilla());
  await expect(page.getByText('mira el puerto')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Deshacer' })).toBeEnabled();
});

test('una fase del plan que esta versión no conoce pide atención, no dice «listo» ni se cae', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const plan = { id: '0197a000-0000-7000-8000-000000000952', puerto: 'Gi0/16', plantilla: 'pc', fase: 'otra_cosa', renglones: [], copiar: [], inverso: [], vecino: null, detalle: 'se cortó a la mitad, revisa el puerto', inicio: new Date().toISOString(), fin: new Date().toISOString(), quien: 'admin', puede: ['deshacer', 'algo_nuevo'], noPuede: [] };
  await page.route('**/puertos/*/plantillas', async (r) => r.fulfill({ json: { plantillas: (await (await r.fetch()).json()).plantillas, ultima: plan } }));
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await expect(page.locator('.fase')).toContainText('se cortó a la mitad');
  await expect(page.locator('.fase')).toHaveClass(/t-aviso/);
  await casa.sim({ evento: 'plan', datos: plan });
  await expect(caja(page, '.atiende')).toContainText('se cortó a la mitad');
  await page.waitForTimeout(7000);
  await expect(caja(page, '.atiende')).toBeVisible(); // se queda hasta cerrarla
});

test('se cortó a la mitad: pide revisarlo, no deja poner otro, y se regresa (con «Entiendo») o se da por bueno', async ({ page, casa, context }) => {
  test.setTimeout(90_000);
  await casa.sim({ silencio: true, dura: 4000 });
  await entrar(page, casa);
  const d = page.getByRole('dialog');
  const aplica = async (texto: string) => {
    await page.getByLabel('Descripción').fill(texto);
    await expect(page.locator('tr', { hasText: `description ${texto}` })).toBeVisible();
    await lee(page);
    await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
    await d.getByLabel('PIN').fill('1234');
    await d.getByRole('button', { name: 'Aplicar' }).click();
    await expect(d).toHaveCount(0);
    await page.waitForTimeout(2600); // ya escribió la descripción
    await casa.sim({ cortar_plan: true });
    await expect(page.locator('.fase')).toContainText('se cortó a la mitad: revisa el puerto');
  };
  await ir(page, casa, plantilla());
  await aplica('mesa uno');
  await expect(caja(page, '.atiende')).toContainText('se cortó a la mitad');
  await expect(page.locator('.fase')).toHaveAttribute('role', 'status');
  await expect(page.locator('tr', { hasText: 'Descripción' })).toContainText('no se sabe');
  for (const n of ['Otro simulacro', 'Comprobar', 'Deshacer', /^Prender/]) await expect(page.getByRole('button', { name: n })).toHaveCount(0);
  // Un lector lo ve sin poder resolverlo.
  const otro = await (await context.browser()!.newContext()).newPage();
  await entrar(otro, casa, 'lector', { idioma: 'en' });
  await ir(otro, casa, plantilla());
  await expect(otro.locator('.fase')).toContainText('it was cut off halfway: check the port');
  await expect(otro.getByRole('button', { name: /Revert|Accept/ })).toHaveCount(0);
  await otro.context().close();
  await page.getByRole('button', { name: 'Regresar' }).click();
  await expect(d).toContainText('puede apagarlo o cambiar su energía');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(d.getByRole('alert')).toContainText('Entiendo');
  await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByRole('button', { name: 'Regresar' }).click();
  await expect(caja(page, '.deshecha')).toContainText('se regresó todo', { timeout: 9000 });
  // Otra vez, y ahora se da por bueno: con su PIN, sin tocar el switch, y deja poner otro.
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  await aplica('mesa dos');
  const lejos = await context.newPage();
  await lejos.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await ir(lejos, casa, '/operacion');
  await lejos.waitForTimeout(600);
  await casa.sim({ repetir_plan: true });
  await expect(caja(lejos, '.atiende')).toContainText('se cortó a la mitad');
  await page.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toContainText('No toca el switch');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Dar por bueno' }).click();
  await expect(d).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Simulacro' })).toBeVisible();
  for (const p of [page, lejos]) await expect(caja(p).filter({ hasText: 'se cortó' })).toHaveCount(0);
});

test('con un plan hecho y sin cerrar no se aplica otro: se dice qué falta, y dar por bueno lo libera', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 800 });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await page.getByLabel('Descripción').fill('mesa uno');
  await expect(page.locator('tr', { hasText: 'description mesa uno' })).toBeVisible();
  await lee(page);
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
  await lee(page);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeEnabled();
});

test('un puerto con configuración que no se reconoce: dice cuál renglón, sin «Reintentar» ni «Aplicar»', async ({ page, casa }) => {
  await casa.sim({ silencio: true, puerto: { puerto: 'Gi0/16', raro: 'ip access-group 10 in' } });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await expect(page.locator('main').getByRole('alert')).toContainText('Puerto con configuración que no reconozco: ip access-group 10 in');
  await expect(page.locator('main').getByRole('button', { name: /Reintentar|Aplicar/ })).toHaveCount(0);
});

test('escribir y pedir enseguida «Leer la de ahora»: lo leído no lo pisa el simulacro que se iba a hacer', async ({ page, casa }) => {
  await casa.sim({ silencio: true, duraTarea: 800 });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await expect(page.locator('table').first()).toBeVisible();
  await page.getByLabel('Descripción').fill('mesa');
  await page.getByRole('button', { name: 'Leer la de ahora' }).click();
  await expect(page.getByText(/Leído del switch/)).toBeVisible();
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await page.waitForTimeout(600);
  await expect(page.getByText(/Leído del switch/)).toBeVisible();
});

test('escribir no le pide nada al equipo: después de escribir hay que volver a leer; si caducó, se dice', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const leidas: (string | null)[] = [];
  page.on('request', (r) => { if (r.url().includes('/simulacro')) leidas.push(new URL(r.url()).searchParams.get('leer')); });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await expect(page.locator('table').first()).toBeVisible();
  await lee(page);
  await page.getByLabel('Descripción').fill('mesa');
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.getByText('primero «Leer la de ahora»')).toBeVisible();
  expect(leidas).toEqual([null, 'true', null]);
  await lee(page);
  await casa.sim({ sinVivo: true });
  await page.getByRole('button', { name: 'Aplicar', exact: true }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Aplicar' }).click();
  await expect(d.getByRole('alert')).toContainText('hace falta el simulacro con la configuración leída ahora');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  expect(leidas.at(-1)).toBe(null);
});

test('lo escrito que no vale no se simula ni se aplica; el simulacro viejo no se puede aplicar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, plantilla());
  await expect(page.locator('table').first()).toBeVisible();
  await page.getByLabel('Descripción').fill('mesa de ñandú');
  await expect(page.getByText('Escribe una descripción válida')).toBeVisible();
  await expect(page.getByLabel('Descripción')).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toHaveCount(0);
  await page.getByLabel('Descripción').fill('mesa');
  await expect(page.locator('tr', { hasText: 'description mesa' })).toBeVisible();
  await lee(page);
  await page.route('**/simulacro?*', async (r) => { await new Promise((ok) => setTimeout(ok, 2500)); await r.continue(); });
  await page.getByLabel('Descripción').fill('mesa 2');
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeDisabled();
  await expect(page.locator('tr', { hasText: 'description mesa 2' })).toBeVisible({ timeout: 6000 });
  await page.unroute('**/simulacro?*');
  await lee(page);
  await expect(page.getByRole('button', { name: 'Aplicar', exact: true })).toBeEnabled();
});

test('auditoría: calificación, gravedad, renglón exacto, comando, lo que no se sabe; silenciar con motivo y quitarlo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/auditoria');
  await expect(page.locator('.mayor')).toContainText('71');
  await expect(page.locator('dl')).toContainText('de 24');
  await expect(page.locator('.lineas').first()).toContainText('118');
  await expect(page.locator('.lineas').nth(1)).toContainText('‹oculto 3fa1›');
  await expect(page.getByText('Falta en «interface GigabitEthernet0/9».')).toBeVisible();
  await expect(page.getByText('Hace falta también la configuración de arranque')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Lo arregla la plantilla PC' })).toHaveAttribute('href', /puerto=Gi0%2F9&plantilla=pc/);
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
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/operacion/auditoria');
  await expect(page.locator('.mayor')).toContainText('71');
  await expect(page.getByRole('button', { name: /ilenciar/ })).toHaveCount(0);
});

test('auditoría sin calificación dice por qué; sin equipos, también', async ({ page, casa }) => {
  let cuerpo: unknown = [];
  await page.route('**/api/v1/operacion/auditoria', async (r) => r.fulfill({ json: cuerpo }));
  await entrar(page, casa);
  await ir(page, casa, '/operacion/auditoria');
  await expect(page.getByText('Todavía no hay un equipo con reglas.')).toBeVisible();
  cuerpo = [{ equipo: 'switch', nombre: 'Switch', respaldo: null, tomado: null, calificacion: null, motivo: 'Todavía no hay un respaldo', revisadas: 0, total: 24, cumplen: 0, hallazgos: [], noSeSabe: [] }];
  await ir(page, casa, '/operacion/auditoria');
  await expect(page.locator('.mayor')).toContainText('Todavía no hay un respaldo');
  await expect(page.getByText('Nada pendiente.')).toHaveCount(0);
});

test('línea de tiempo: por día, renglones, candidatos, intervalo, lo que no se sabe y lo ajeno aparte', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/cambios');
  const li = (t: string) => page.locator('li', { hasText: t }).first();
  await expect(li('Reiniciar enlace en Gi0/9')).toContainText('admin, desde 192.0.2.60');
  await expect(page.getByText('Se renombró un equipo')).toHaveCount(0); // inventario y efectos, apagados
  await li('Para PC en Gi0/13').locator('summary').click();
  await expect(li('Para PC en Gi0/13').locator('.r.cambia')).toContainText('description mesa');
  await expect(li('Para PC en Gi0/13').locator('.r.agrega')).toContainText('bpduguard');
  await expect(li('Para PC en Gi0/13').getByRole('link', { name: 'Comparar completos' })).toHaveAttribute('href', '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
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
  await expect(page).toHaveURL(/otros=si/);
  await page.getByRole('button', { name: 'Cargar más' }).click();
  await expect(page.getByText(/Antes del .* no hay con qué comparar/)).toBeVisible();
});

test('línea de tiempo: los filtros van al servidor y a la dirección; lo nuevo se ofrece sin mover lo que se lee', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const pedidas: URLSearchParams[] = [];
  page.on('request', (r) => { if (r.url().includes('linea-tiempo')) pedidas.push(new URL(r.url()).searchParams); });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/cambios?equipo=switch&tipo=plan&q=Gi0%2F13&desde=2026-01-02&hasta=2026-01-03&tipo2=x');
  await page.waitForTimeout(500);
  expect(Object.fromEntries(pedidas[0]!)).toMatchObject({ equipo: 'switch', tipo: 'plan', q: 'Gi0/13', desde: new Date('2026-01-02T00:00:00-06:00').toISOString(), hasta: new Date(new Date('2026-01-04T00:00:00-06:00').getTime() - 1).toISOString() });
  await expect(page.getByText('Ningún cambio con esos filtros.')).toBeVisible();
  await page.getByRole('button', { name: 'Quitar filtros' }).click();
  await expect(page).toHaveURL(/cambios\?tipo2=x$/);
  await expect(page.locator('summary').first()).toBeVisible();
  await page.getByLabel('Texto').pressSequentially('guardó', { delay: 30 });
  await expect(page.locator('time')).toHaveCount(1);
  expect(pedidas.filter((p) => p.get('q')?.startsWith('gu')).length).toBe(1); // se espera a que se termine de escribir
  const antes = pedidas.length;
  await casa.sim({ evento: 'inventario', datos: { objeto: 'linea', id: 'linea', revision: 1 } });
  const nuevos = page.getByRole('button', { name: 'Hay cambios nuevos: ver' });
  await expect(nuevos).toBeVisible();
  expect(pedidas.length).toBe(antes);
  await nuevos.click();
  await expect(nuevos).toHaveCount(0);
  expect(pedidas.length).toBe(antes + 1);
  await ir(page, casa, '/operacion/cambios?equipo=inventado&tipo=raro&desde=ayer');
  await expect(page.getByLabel('Equipo')).toHaveValue('');
  await expect(page.locator('summary').first()).toBeVisible();
});

for (const idioma of ['es', 'en']) test(`${idioma}: las tres caben en 360 px y pasan AA`, async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 740 });
  await entrar(page, casa, 'admin', { idioma, reducirMovimiento: true });
  for (const ruta of [plantilla('Gi0/9'), plantilla('Gi0/16', 'ap'), '/operacion/auditoria', '/operacion/cambios']) {
    await ir(page, casa, ruta);
    await page.waitForTimeout(900);
    for (const s of await page.locator('main summary').all().then((l) => l.slice(0, 6))) await s.click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), ruta).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${ruta} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  }
});
