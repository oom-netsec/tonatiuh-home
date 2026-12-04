// Dos idiomas por cuenta (ADR 0011).
import type { Page } from '@playwright/test';
import enBase from '../../src/lib/idioma/en/base';
import enResto from '../../src/lib/idioma/en/resto';
import esBase from '../../src/lib/idioma/es/base';
import esResto from '../../src/lib/idioma/es/resto';
import { entrar, expect, ir, mandar, RUTAS, test } from './base';

type Cat = Record<string, Record<string, string | { one: string; other: string }>>;
const es = { ...esBase, ...esResto } as unknown as Cat, en = { ...enBase, ...enResto } as unknown as Cat;
const textos = (c: Cat) => Object.values(c).flatMap((d) => Object.values(d)).flatMap((m) => (typeof m === 'string' ? [m] : [m.one, m.other])).map((x) => x.trim());
const ingles = new Set(textos(en).map((x) => x.toLowerCase()));
/** Frases del español que no pueden verse en inglés. */
const soloEs = new Set(textos(es).filter((x) => !x.includes('{') && /[a-záéíóú]{3}/i.test(x) && !ingles.has(x.toLowerCase())));
const leido = (page: Page) => page.evaluate(() => {
  const r = new Set<string>(), w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT), p = new Map<Element, string>();
  while (w.nextNode()) { const q = w.currentNode.parentElement; if (q && !['SCRIPT', 'STYLE', 'NOSCRIPT'].includes(q.tagName)) p.set(q, (p.get(q) ?? '') + (w.currentNode as Text).data); }
  for (const v of p.values()) r.add(v.replace(/\s+/g, ' ').trim());
  for (const e of document.querySelectorAll('[aria-label],[title],[placeholder],[alt],[data-e]')) for (const k of ['aria-label', 'title', 'placeholder', 'alt', 'data-e']) { const v = e.getAttribute(k); if (v) r.add(v.trim()); }
  return [...r];
});

for (const usuario of ['admin', 'lector'] as const) test(`en inglés ninguna pantalla deja español de la interfaz (${usuario})`, async ({ page, casa }) => {
  test.setTimeout(150_000);
  let datos = '';
  page.on('response', (r) => { if (r.url().includes('/api/v1/') && !r.url().endsWith('/eventos')) void r.text().then((t) => { datos += t; }).catch(() => {}); });
  await casa.sim({ silencio: true });
  await entrar(page, casa, usuario, { idioma: 'en' });
  const mal: string[] = [];
  for (const r of RUTAS) {
    await ir(page, casa, r);
    await page.waitForTimeout(500);
    for (const x of await leido(page)) if (soloEs.has(x) && !datos.includes(`"${x}"`)) mal.push(`${r}: ${x}`);
  }
  expect(mal).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.lang)).toBe('en-US');
});

test('Ajustes: cambia sin recargar, con `lang`, foco, aviso y título; se recuerda en el aparato', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes');
  await page.evaluate(() => { (window as any).sinRecargar = true; });
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  const bajo: string[] = [];
  page.on('request', (r) => { if (r.url().endsWith('.js')) bajo.push(r.url()); });
  await page.getByRole('radio', { name: 'English' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Appearance');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
  await expect(page.getByRole('status').getByText('Now in English.')).toBeVisible();
  await expect(page.getByRole('radio', { name: 'English' })).toBeFocused();
  await expect(page.getByRole('radio', { name: 'English' })).toBeChecked();
  expect(bajo.length).toBeGreaterThan(0); // el otro idioma se baja al pedirlo
  await expect(page).toHaveTitle('Settings · Tonatiuh');
  await page.getByRole('link', { name: 'Devices', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName('Devices');
  await expect(page.locator('tbody tr', { hasText: 'Cámara Garage' })).toBeVisible(); // lo del dueño no se traduce
  await expect(page.locator('tbody')).toContainText(/\d+ (min|h|d).* ago|now/);
  expect(await page.evaluate(() => (window as any).sinRecargar)).toBe(true);
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName('Devices');
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await page.getByRole('radio', { name: 'Español' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  await expect(page.locator('html')).toHaveAttribute('lang', 'es-MX');
});

test('la cuenta manda sobre el aparato: se usa al entrar y el cambio se guarda en ella', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.addInitScript(() => { if (!localStorage.getItem('tonatiuh.idioma')) localStorage.setItem('tonatiuh.idioma', 'es'); });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/ajustes');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Appearance');
  const guarda = page.waitForRequest((r) => r.url().endsWith('/sesion/preferencias') && r.method() === 'PUT');
  await page.getByRole('radio', { name: 'Español' }).click();
  expect((await guarda).postDataJSON()).toMatchObject({ idioma: 'es', tema: 'oro' });
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  await page.evaluate(() => localStorage.setItem('tonatiuh.idioma', 'en')); // otro aparato
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
});

test('textos del servidor: se traducen al llegar, por respuesta, por evento y por error; sin clave o con un dato que falta, el español', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/operacion/salud', (r) => r.fulfill({ json: [
    { nivel: 'problema', regla: 'caidas', objeto: 'Gi0/7', equipo: null, puerto: 'Gi0/7', nombre: 'Consola', que: 'Se cayó 3 veces en 7 días', revisar: 'Cable flojo', textos: { que: { clave: 'hallazgo.caidas.que', datos: { n: 3 } }, revisar: { clave: 'hallazgo.caidas.revisar', datos: {} } } },
    { nivel: 'revisar', regla: 'a', objeto: 'A', equipo: null, que: 'Frase nueva sin catálogo', revisar: 'Señal', textos: { que: { clave: 'hallazgo.nueva.que', datos: {} }, revisar: { clave: 'hallazgo.mala_senal.que', datos: {} } } },
    { nivel: 'info', regla: 'respaldo', objeto: 'Switch 3560-CX', equipo: null, que: 'x', revisar: 'y', textos: { objeto: { clave: 'respaldo.equipo.switch', datos: {} } } },
  ] }));
  await page.route('**/api/v1/operacion/incidentes*', (r) => r.fulfill({ json: [{ id: '1', inicio: new Date().toISOString(), fin: null, causa: 'puerto', titulo: 'Se cayó solo Link-to-Proveedor (Gi0/1) 3 veces', porque: 'El resto siguió. Después rebotó DVR (Gi0/9).', linea: [{ cuando: new Date().toISOString(), texto: 'Sala volvió', fuente: 'wifi', textos: { texto: { clave: 'incidente.linea.volvio', datos: { equipo: 'Sala' } } } }], textos: { titulo: { clave: 'incidente.puerto.titulo', datos: { puerto: [{ puerto: 'Gi0/1', descripcion: 'Link-to-Proveedor' }], n: 3 } }, 'porque.0': { clave: 'incidente.puerto.porque', datos: {} }, 'porque.1': { clave: 'incidente.rebotes', datos: { puertos: [{ puerto: 'Gi0/9', descripcion: 'DVR' }, { puerto: 'Gi0/5', descripcion: null }] } } } }] }));
  await page.route('**/api/v1/red/wifi/vecinos', (r) => r.fulfill({ status: 503, json: { codigo: 'sin_datos', mensaje: 'Aún no hay lectura', idPeticion: '-', textos: { mensaje: { clave: 'error.sin_datos.vecinas', datos: {} } } } }));
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/operacion');
  await expect(page.getByText('Went down 3 times in 7 days')).toBeVisible();
  await expect(page.getByText('Check: a loose cable, or the device')).toBeVisible();
  await expect(page.getByText('Frase nueva sin catálogo')).toBeVisible();
  await expect(page.getByText('Check: señal')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Switch', exact: true })).toBeVisible();
  await ir(page, casa, '/operacion/incidentes');
  await expect(page.getByRole('heading', { name: 'Only Link-to-Proveedor (Gi0/1) went down, 3 times' })).toBeVisible();
  await expect(page.locator('summary')).toContainText('its cable is failing. Then DVR (Gi0/9) and Gi0/5 flapped.');
  await expect(page.getByText('Sala came back')).toBeAttached();
  await ir(page, casa, '/red/vecinos');
  await expect(page.getByText("There's no reading of neighboring networks yet")).toBeVisible();
  // en español no se toca nada ni se baja el catálogo
  const js: string[] = [];
  page.on('response', (r) => { if (r.url().endsWith('.js')) void r.text().then((x) => js.push(x)).catch(() => {}); });
  await page.evaluate(() => fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: 'oro', nivel: 'base', reducirMovimiento: false, idioma: 'es' }) }));
  await page.evaluate(() => localStorage.setItem('tonatiuh.idioma', 'es'));
  await ir(page, casa, '/operacion');
  await expect(page.getByText('Se cayó 3 veces en 7 días')).toBeVisible();
  expect(js.join('')).not.toContain('Went down {n} times');
});

test('cambiar de idioma vuelve a pedir lo del servidor: no queda nada en el otro', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/casa', async (r) => { const x = await (await r.fetch()).json(); x.ultimaCaida = { ...x.ultimaCaida, titulo: 'Sin internet', textos: { titulo: { clave: 'incidente.internet.titulo', datos: {} } } }; await r.fulfill({ json: x }); });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/');
  await expect(page.locator('.lado a.renglon')).toContainText('No internet');
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await page.getByRole('radio', { name: 'Español' }).click();
  await page.getByRole('link', { name: 'Casa', exact: true }).click();
  await expect(page.locator('.lado a.renglon')).toContainText('Sin internet');
});

test('bitácora por valor, guías y planos con su idioma, llave de pared con el suyo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route('**/api/v1/operacion/bitacora?*', async (r) => { const x = await (await r.fetch()).json(); x.datos[0].que = 'respaldo: tomar'; x.datos[1].que = 'algo nuevo'; await r.fulfill({ json: x }); });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/operacion/bitacora');
  await expect(page.getByText('backup: take')).toBeVisible();
  await expect(page.getByText('algo nuevo')).toBeVisible();
  const guias = page.waitForRequest((r) => r.url().includes('/equipos/guias?'));
  await ir(page, casa, '/equipos/guias');
  expect((await guias).url()).toContain('idioma=en');
  await ir(page, casa, '/red/distancia');
  await page.getByRole('button', { name: 'Export floor plan' }).click();
  const plano = page.waitForRequest((r) => r.url().includes('/casa/planos'));
  await page.getByRole('button', { name: 'The whole house on one page' }).click();
  expect((await plano).url()).toContain('idioma=en');
  await ir(page, casa, '/ajustes/pared');
  await page.getByPlaceholder(/Display name/).fill('Kitchen');
  await page.getByLabel('Language').selectOption('es');
  await page.getByRole('button', { name: 'Create key' }).click();
  await page.getByLabel('PIN').fill('1234');
  const crea = page.waitForRequest((r) => r.url().endsWith('/ajustes/paredes') && r.method() === 'POST');
  await page.getByRole('dialog').getByRole('button', { name: 'Create key' }).click();
  expect((await crea).postDataJSON()).toEqual({ nombre: 'Kitchen', idioma: 'es' });
});

test.describe('navegador en inglés', () => {
  test.use({ locale: 'en-US' });
  test('la entrada sale en inglés y no se baja el español', async ({ page, casa }) => {
    const js: Promise<string>[] = [];
    page.on('response', (r) => { if (r.url().endsWith('.js')) js.push(r.text().catch(() => '')); });
    await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
    await page.goto(casa.base);
    await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible();
    const todo = (await Promise.all(js)).join('\n');
    expect(todo).toContain('The home network keeps working without it.');
    expect(todo).not.toContain('La red de la casa sigue funcionando sin él.');
  });
});

for (const [an, al] of [[390, 844], [834, 1194], [1366, 900]] as const) test(`en inglés a ${an} px nada se sale`, async ({ page, casa }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: an, height: al });
  await casa.sim({ silencio: true });
  await entrar(page, casa, 'admin', { reducirMovimiento: true, idioma: 'en' });
  const mal: string[] = [];
  for (const r of RUTAS) { await ir(page, casa, r); await page.waitForTimeout(350); const x = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth); if (x > 0) mal.push(`${r}: ${x}`); }
  expect(mal).toEqual([]);
});

test('una acción y su diálogo salen en inglés', async ({ page, casa }) => {
  await casa.sim({ silencio: true, dura: 3000 });
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await mandar(page, 'Quick actions', 'Power-cycle PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('I understand what goes down').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Power-cycle PoE' }).click();
  await expect(page.locator('.curso')).toContainText('Power-cycle PoE on Gi0/9');
  await expect(page.getByText('Wait for it to finish: Power-cycle PoE on Gi0/9.')).toBeVisible();
});
