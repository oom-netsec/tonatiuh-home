// Two languages per account (ADR 0011).
import type { Page } from '@playwright/test';
import inBase from '../../src/lib/language/en/base';
import inRest from '../../src/lib/language/en/rest';
import isBase from '../../src/lib/language/es/base';
import isRest from '../../src/lib/language/es/rest';
import { login, expect, go, send, ROUTES, test } from './base';

type Cat = Record<string, Record<string, string | { one: string; other: string }>>;
const es = { ...isBase, ...isRest } as unknown as Cat, en = { ...inBase, ...inRest } as unknown as Cat;
const texts = (c: Cat) => Object.values(c).flatMap((d) => Object.values(d)).flatMap((m) => (typeof m === 'string' ? [m] : [m.one, m.other])).map((x) => x.trim());
const english = new Set(texts(en).map((x) => x.toLowerCase()));
/** Spanish phrases that must not show in English. */
const onlyEs = new Set(texts(es).filter((x) => !x.includes('{') && /[a-záéíóú]{3}/i.test(x) && !english.has(x.toLowerCase())));
const read = (page: Page) => page.evaluate(() => {
  const r = new Set<string>(), w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT), p = new Map<Element, string>();
  while (w.nextNode()) { const q = w.currentNode.parentElement; if (q && !['SCRIPT', 'STYLE', 'NOSCRIPT'].includes(q.tagName)) p.set(q, (p.get(q) ?? '') + (w.currentNode as Text).data); }
  for (const v of p.values()) r.add(v.replace(/\s+/g, ' ').trim());
  for (const e of document.querySelectorAll('[aria-label],[title],[placeholder],[alt],[data-e]')) for (const k of ['aria-label', 'title', 'placeholder', 'alt', 'data-e']) { const v = e.getAttribute(k); if (v) r.add(v.trim()); }
  return [...r];
});

for (const user of ['admin', 'viewer'] as const) test(`en inglés ninguna pantalla deja español de la interfaz (${user})`, async ({ page, home }) => {
  test.setTimeout(150_000);
  let data = '';
  page.on('response', (r) => { if (r.url().includes('/api/v1/') && !r.url().endsWith('/events')) void r.text().then((t) => { data += t; }).catch(() => {}); });
  await home.sim({ silence: true });
  await login(page, home, user, { language: 'en' });
  const badStreams: string[] = [];
  for (const r of ROUTES) {
    await go(page, home, r);
    await page.waitForTimeout(500);
    for (const x of await read(page)) if (onlyEs.has(x) && !data.includes(`"${x}"`) && !data.includes(` ${x}"`)) badStreams.push(`${r}: ${x}`);
  }
  expect(badStreams).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.lang)).toBe('en-US');
});

test('Ajustes: cambia sin recargar, con `lang`, foco, aviso y título; se recuerda en el aparato', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings');
  await page.evaluate(() => { (window as any).noReload = true; });
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  const low: string[] = [];
  page.on('request', (r) => { if (r.url().endsWith('.js')) low.push(r.url()); });
  await page.getByRole('radio', { name: 'English' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Appearance');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
  await expect(page.getByRole('status').getByText('Now in English.')).toBeVisible();
  await expect(page.getByRole('radio', { name: 'English' })).toBeFocused();
  await expect(page.getByRole('radio', { name: 'English' })).toBeChecked();
  expect(low.length).toBeGreaterThan(0); // the other language is downloaded when requested
  await expect(page).toHaveTitle('Settings · Tonatiuh');
  await page.getByRole('link', { name: 'Devices', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName('Devices');
  await expect(page.locator('tbody tr', { hasText: 'Cámara Cochera' })).toBeVisible(); // the owner's data is not translated
  await expect(page.locator('tbody')).toContainText(/\d+ (min|h|d).* ago|now/);
  expect(await page.evaluate(() => (window as any).noReload)).toBe(true);
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName('Devices');
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await page.getByRole('radio', { name: 'Español' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  await expect(page.locator('html')).toHaveAttribute('lang', 'es-MX');
});

test('la cuenta manda sobre el aparato: se usa al entrar y el cambio se guarda en ella', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.addInitScript(() => { if (!localStorage.getItem('tonatiuh.language')) localStorage.setItem('tonatiuh.language', 'es'); });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/settings');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Appearance');
  const saves = page.waitForRequest((r) => r.url().endsWith('/session/preferences') && r.method() === 'PUT');
  await page.getByRole('radio', { name: 'Español' }).click();
  expect((await saves).postDataJSON()).toMatchObject({ language: 'es', theme: 'gold' });
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
  await page.evaluate(() => localStorage.setItem('tonatiuh.language', 'en')); // another device
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Apariencia');
});

test('textos del servidor: se traducen al llegar, por respuesta, por evento y por error; sin clave o con un dato que falta, el español', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/operations/health', (r) => r.fulfill({ json: [
    { level: 'problem', rule: 'outages', object: 'Gi0/7', device: null, port: 'Gi0/7', name: 'Consola', what: 'Se cayó 3 veces en 7 días', review: 'Cable flojo', texts: { what: { key: 'finding.outages.what', data: { n: 3 } }, review: { key: 'finding.outages.review', data: {} } } },
    { level: 'review', rule: 'a', object: 'A', device: null, what: 'Frase nueva sin catálogo', review: 'Señal', texts: { what: { key: 'hallazgo.new.what', data: {} }, review: { key: 'finding.bad_signal.what', data: {} } } },
    { level: 'info', rule: 'backup', object: 'Switch 3560-CX', device: null, what: 'x', review: 'y', texts: { object: { key: 'backup.device.switch', data: {} } } },
  ] }));
  await page.route('**/api/v1/operations/incidents*', (r) => r.fulfill({ json: [{ id: '1', start: new Date().toISOString(), end: null, cause: 'port', title: 'Se cayó solo Uplink-modem (Gi0/8) 3 veces', why: 'El resto siguió. Después rebotó DVR (Gi0/9).', line: [{ when: new Date().toISOString(), text: 'Sala volvió', source: 'wifi', texts: { text: { key: 'incident.timeline.came_back', data: { device: 'Sala' } } } }], texts: { title: { key: 'incident.port.title', data: { port: [{ port: 'Gi0/8', description: 'Uplink-modem' }], n: 3 } }, 'why.0': { key: 'incident.port.why', data: {} }, 'why.1': { key: 'incident.flaps', data: { ports: [{ port: 'Gi0/9', description: 'DVR' }, { port: 'Gi0/5', description: null }] } } } }] }));
  await page.route('**/api/v1/network/wifi/neighbors', (r) => r.fulfill({ status: 503, json: { code: 'no_data', message: 'Aún no hay lectura', requestId: '-', texts: { message: { key: 'error.no_data.neighbors', data: {} } } } }));
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/operations');
  await expect(page.getByText('Went down 3 times in 7 days')).toBeVisible();
  await expect(page.getByText('Check: a loose cable, or the device')).toBeVisible();
  await expect(page.getByText('Frase nueva sin catálogo')).toBeVisible();
  await expect(page.getByText('Check: señal')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Switch', exact: true })).toBeVisible();
  await go(page, home, '/operations/incidents');
  await expect(page.getByRole('heading', { name: 'Only Uplink-modem (Gi0/8) went down, 3 times' })).toBeVisible();
  await expect(page.locator('summary')).toContainText('its cable is failing. Then DVR (Gi0/9) and Gi0/5 flapped.');
  await expect(page.getByText('Sala came back')).toBeAttached();
  await go(page, home, '/network/neighbors');
  await expect(page.getByText("There's no reading of neighboring networks yet")).toBeVisible();
  // in Spanish nothing is touched and the catalog is not downloaded
  const js: string[] = [];
  page.on('response', (r) => { if (r.url().endsWith('.js')) void r.text().then((x) => js.push(x)).catch(() => {}); });
  await page.evaluate(() => fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: false, language: 'es' }) }));
  await page.evaluate(() => localStorage.setItem('tonatiuh.language', 'es'));
  await go(page, home, '/operations');
  await expect(page.getByText('Se cayó 3 veces en 7 días')).toBeVisible();
  expect(js.join('')).not.toContain('Went down {n} times');
});

test('cambiar de idioma vuelve a pedir lo del servidor: no queda nada en el otro', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/home', async (r) => { const x = await (await r.fetch()).json(); x.lastOutage = { ...x.lastOutage, title: 'Sin internet', texts: { title: { key: 'incident.internet.title', data: {} } } }; await r.fulfill({ json: x }); });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/');
  await expect(page.locator('.side a.line')).toContainText('No internet');
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await page.getByRole('radio', { name: 'Español' }).click();
  await page.getByRole('link', { name: 'Casa', exact: true }).click();
  await expect(page.locator('.side a.line')).toContainText('Sin internet');
});

test('bitácora por valor, guías y planos con su idioma, llave de pared con el suyo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route('**/api/v1/operations/auditLog?*', async (r) => { const x = await (await r.fetch()).json(); x.data[0].what = 'respaldo: tomar'; x.data[1].what = 'algo nuevo'; await r.fulfill({ json: x }); });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/operations/audit-log');
  await expect(page.getByText('backup: take')).toBeVisible();
  await expect(page.getByText('algo nuevo')).toBeVisible();
  const guides = page.waitForRequest((r) => r.url().includes('/devices/guides?'));
  await go(page, home, '/devices/guides');
  expect((await guides).url()).toContain('language=en');
  await go(page, home, '/network/distance');
  await page.getByRole('button', { name: 'Export floor plan' }).click();
  const floorPlan = page.waitForRequest((r) => r.url().includes('/home/floorPlans'));
  await page.getByRole('button', { name: 'The whole house on one page' }).click();
  expect((await floorPlan).url()).toContain('language=en');
  await go(page, home, '/settings/wall');
  await page.getByPlaceholder(/Display name/).fill('Kitchen');
  await page.getByLabel('Language').selectOption('es');
  await page.getByRole('button', { name: 'Create key' }).click();
  await page.getByLabel('PIN').fill('1234');
  const creates = page.waitForRequest((r) => r.url().endsWith('/settings/walls') && r.method() === 'POST');
  await page.getByRole('dialog').getByRole('button', { name: 'Create key' }).click();
  expect((await creates).postDataJSON()).toEqual({ name: 'Kitchen', language: 'es' });
});

test.describe('navegador en inglés', () => {
  test.use({ locale: 'en-US' });
  test('la entrada sale en inglés y no se baja el español', async ({ page, home }) => {
    const js: Promise<string>[] = [];
    page.on('response', (r) => { if (r.url().endsWith('.js')) js.push(r.text().catch(() => '')); });
    await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
    await page.goto(home.base);
    await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible();
    const all = (await Promise.all(js)).join('\n');
    expect(all).toContain('The home network keeps working without it.');
    expect(all).not.toContain('La red de la casa sigue funcionando sin él.');
  });
});

for (const [an, al] of [[390, 844], [834, 1194], [1366, 900]] as const) test(`en inglés a ${an} px nada se sale`, async ({ page, home }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: an, height: al });
  await home.sim({ silence: true });
  await login(page, home, 'admin', { reduceMotion: true, language: 'en' });
  const badStreams: string[] = [];
  for (const r of ROUTES) { await go(page, home, r); await page.waitForTimeout(350); const x = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth); if (x > 0) badStreams.push(`${r}: ${x}`); }
  expect(badStreams).toEqual([]);
});

test('una acción y su diálogo salen en inglés', async ({ page, home }) => {
  await home.sim({ silence: true, lasts: 3000 });
  await login(page, home, 'admin', { language: 'en' });
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/9:/ }).click();
  await send(page, 'Quick actions', 'Power-cycle PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('I understand what goes down').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Power-cycle PoE' }).click();
  await expect(page.locator('.progress')).toContainText('Power-cycle PoE on Gi0/9');
  await expect(page.getByText('Wait for it to finish: Power-cycle PoE on Gi0/9.')).toBeVisible();
});
