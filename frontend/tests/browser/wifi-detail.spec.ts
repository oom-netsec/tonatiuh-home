// Blocking on the Wi-Fi and the device detail.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

const TEL = '00:00:5e:00:53:16', NO = '00:00:5e:00:53:5a', TABLET = '00:00:5e:00:53:18';
const blo = (p: Page) => p.getByRole('region', { name: 'Bloqueados' });
const opens = async (p: Page, home: any, mac: string) => { await go(p, home, `/network/record/${mac}`); await p.getByRole('button', { name: 'Bloquear en el Wi-Fi…' }).click(); return p.getByRole('dialog'); };
const fills = async (d: ReturnType<Page['getByRole']>, name: RegExp, writes: string) => { await d.getByRole('checkbox', { name: /Lo leí/ }).check(); await d.getByLabel('Motivo').fill('Se perdió en el camión'); await d.getByLabel(name).fill(writes); await d.getByLabel('PIN').fill('1234'); };

test('bloquear: dice a quién y qué no alcanza, pide leerlo, motivo, nombre y PIN; acaba al leer la lista', async ({ page, home }) => {
  await home.sim({ silence: true });
  const sent: any[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/network/wifi/blocks')) sent.push({ ...r.postDataJSON(), pin: r.headers()['x-pin'] }); });
  await login(page, home);
  const d = await opens(page, home, TEL);
  await expect(d.getByRole('heading')).toHaveText('Bloquear en el Wi-Fi: Teléfono A');
  await expect(d).toContainText(TEL);
  await expect(d.locator('.strong')).toContainText('puede volver a entrar con otra'); // private MAC
  const b = d.getByRole('button', { name: 'Bloquear', exact: true });
  await expect(b).toBeDisabled();
  await fills(d, /Escribe «Teléfono A»/, 'teléfono b');
  await expect(b).toBeDisabled(); // it is not its name
  await d.getByLabel(/Escribe «Teléfono A»/).fill('teléfono a');
  await d.getByLabel('PIN').fill('9999');
  await b.click();
  await expect(d.getByRole('alert')).toHaveText('Ese PIN no es');
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await d.getByLabel('PIN').fill('1234');
  await b.click();
  await expect(d).toHaveCount(0);
  await expect(page.locator('.progress')).toContainText('Bloquear en el Wi-Fi: Teléfono A');
  await expect(page.locator('.progress .box.done')).toContainText('Bloqueado: está en la lista del controlador');
  expect(sent.at(-1)).toEqual({ action: 'block', mac: TEL, name: 'Teléfono A', reason: 'Se perdió en el camión', confirmed: true, pin: '1234' });
  await go(page, home, '/network/wifi');
  await expect(blo(page).locator('li', { hasText: 'Teléfono A' })).toContainText('Se perdió en el camión');
  await expect(page.locator('tr', { hasText: 'Teléfono A' }).locator('.chip')).toHaveText('Bloqueado');
});

test('sin nombre se confirma con los últimos 4 de la MAC; si cambió de nombre se vuelve a empezar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  const d = await opens(page, home, NO);
  await expect(d.getByRole('heading')).toContainText('Aparato sin identificar');
  await fills(d, /últimos 4 de la MAC \(53:5a\)/, '535A');
  await home.sim({ block: { name: 'Laptop de visita' } });
  await d.getByRole('button', { name: 'Bloquear', exact: true }).click();
  await expect(d.getByRole('alert')).toContainText('Su nombre ya no es ese: vuelve a mirar a quién es. Ahora es Laptop de visita.');
  await expect(d.getByRole('checkbox', { name: /Lo leí/ })).not.toBeChecked();
  await expect(d.getByLabel(/Escribe «Laptop de visita»/)).toHaveValue('');
});

test('lo que no se puede lo dice: intocable, de la red y sin cupo; por cable avisa que no lo saca', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  let d = await opens(page, home, TABLET);
  await expect(d.getByRole('status')).toContainText('«iPad» (00:00:5e:00:53:18) es intocable: no se bloquea');
  await expect(d.getByLabel('PIN')).toHaveCount(0);
  await d.getByRole('button', { name: 'Cerrar' }).click();
  await go(page, home, `/devices/${uid(2)}`);
  await page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' }).click();
  await expect(page.getByRole('dialog')).toContainText('«Switch» es parte de la red');
  d = await opens(page, home, '00:00:5e:00:53:0c'); // the TV, wired
  await expect(d.locator('.strong')).toContainText('Ahora entra por Gi0/6: bloquearlo no lo saca de ahí');
  await home.sim({ block: { remain: 0 } });
  await fills(d, /Escribe «Televisión»/, 'Televisión');
  await d.getByRole('button', { name: 'Bloquear', exact: true }).click();
  await expect(d.getByRole('alert')).toContainText('A lo más 5 bloqueos por hora');
});

test('desbloquear: solo lo puesto a mano, con PIN; si se corta, no se sabe cómo quedó', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const li = (t: string) => blo(page).locator('.list > li', { hasText: t });
  await expect(li('00:00:5e:00:53:5d')).toContainText('Lo excluyó el controlador solo');
  await expect(li('00:00:5e:00:53:5d').getByRole('button')).toHaveCount(0);
  await expect(li('00:00:5e:00:53:5c')).toContainText('El controlador dice: «puesta en consola»');
  const d = page.getByRole('dialog');
  await li('00:00:5e:00:53:5c').getByRole('button').click();
  await expect(d).toContainText('No lo puso Tonatiuh');
  await home.sim({ block: { review: true } });
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Desbloquear' }).click();
  await expect(page.locator('.progress .box.attends')).toContainText('no se sabe cómo quedó');
  await page.getByRole('button', { name: 'Quitar aviso' }).click();
  await home.sim({ block: { review: false } });
  await li('Tableta ejemplo').getByRole('button').click();
  await expect(d).not.toContainText('No lo puso Tonatiuh');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Desbloquear' }).click();
  await expect(li('Tableta ejemplo')).toHaveCount(0);
  await expect(page.locator('.progress .box.done')).toContainText('ya no está en la lista');
});

test('estados: sin configurar dice qué falta y no ofrece nada; lista nula no es «ninguno»; huella cambiada', async ({ page, home }) => {
  await home.sim({ silence: true, block: { state: 'not_configured' } });
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(blo(page)).toContainText('Falta en el servidor: la llave, la huella del controlador y la lista de intocables.');
  await expect(page.getByRole('button', { name: /^(Bloquear|Desbloquear)/ })).toHaveCount(0);
  await expect(blo(page)).not.toContainText('Nadie está bloqueado');
  await expect((await opens(page, home, TEL)).getByRole('status')).toContainText('no está configurado en el ejecutor');
  await home.sim({ block: { state: 'not_answering', never: true } });
  await go(page, home, '/network/wifi');
  await expect(blo(page)).toContainText('No se sabe a quién bloquea');
  await expect(blo(page)).not.toContainText('Nadie está bloqueado');
  await home.sim({ block: { state: 'fingerprint', never: false } });
  await page.getByRole('button', { name: 'Leer otra vez' }).click();
  await expect(blo(page)).toContainText('No es el controlador que se conocía');
  await expect(blo(page)).toContainText(/Leída hace 1 h \d+ min/);
  for (const b of await blo(page).getByRole('button', { name: /^Desbloquear/ }).all()) await expect(b).toBeDisabled();
});

test('si el controlador tarda, lo dice y se completa solo al llegar la lista', async ({ page, home }) => {
  await home.sim({ silence: true });
  let takes = true;
  await page.route(/\/network\/wifi\/blocks(\/[0-9a-f%:A-F]+)?$/, (r) => (takes && r.request().method() === 'GET' ? r.fulfill({ status: 503, json: { code: 'no_data', message: 'Todavía se está leyendo', requestId: '-' } }) : r.fallback()));
  await login(page, home);
  await go(page, home, '/network/wifi');
  await expect(blo(page)).toContainText('Todavía se está leyendo');
  const d = await opens(page, home, TEL);
  await expect(d.getByRole('alert')).toHaveText('Todavía se está leyendo');
  takes = false;
  await home.sim({ event: 'inventory', data: { object: 'blocks', id: '', revision: 1 } });
  await expect(d.getByRole('checkbox', { name: /Lo leí/ })).toBeVisible();
  await expect(d.getByRole('alert')).toHaveCount(0);
  takes = true;
  await go(page, home, '/network/wifi');
  await expect(blo(page)).toContainText('Todavía se está leyendo');
  takes = false;
  // The freshly loaded page opens its live connection after a while: an event sent before does not reach it. It is resent until it arrives.
  let revision = 2;
  await expect(async () => { await home.sim({ event: 'inventory', data: { object: 'blocks', id: '', revision: revision++ } }); await expect(blo(page).locator('.list > li', { hasText: 'Tableta ejemplo' })).toBeVisible({ timeout: 1000 }); }).toPass();
});

test('los avisos generales salen siempre, aunque los de la MAC vengan vacíos', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route(/\/network\/wifi\/blocks\/[0-9a-f%:A-F]+$/, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, notices: [], texts: {} } }); });
  await login(page, home);
  const d = await opens(page, home, TEL);
  await expect(d).toContainText('Nunca se guarda en el controlador: si se reinicia, puede perderse');
  await expect(d).toContainText('Solo alcanza a los AP de este controlador: no a lo que entra por cable o por otro router');
});

test('en la lista de clientes: lo puesto a mano se marca y se desbloquea ahí; lo que excluyó el controlador se dice distinto y no se ofrece', async ({ page, home }) => {
  await home.sim({ silence: true });
  // Just blocked: the controller still shows them for a moment.
  await page.route('**/api/v1/network/wifi/clients', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: [...l, ...[[94, 'Tableta ejemplo'], [93, null]].map(([n, name]) => ({ ...l[1], mac: `00:00:5e:00:53:${(n as number).toString(16)}`, device: null, name, ip: `192.0.2.${70 + (n as number)}` }))] }); });
  await login(page, home);
  await go(page, home, '/network/wifi');
  const row = (t: string) => page.locator('tbody tr', { hasText: t });
  await expect(row('192.0.2.163').locator('.chip')).toHaveText('Excluido por el controlador');
  await expect(row('192.0.2.163').getByRole('button', { name: /bloquear/i })).toHaveCount(0); // the Wi-Fi detail is offered
  await expect(row('Tableta ejemplo').locator('.chip')).toHaveText('Bloqueado');
  await row('Tableta ejemplo').getByRole('button', { name: /^Desbloquear/ }).click();
  await expect(page.getByRole('dialog')).toContainText('Podrá volver a entrar');
});

test('un lector ve la lista y no manda; mirar una ficha no le pregunta nada al controlador', async ({ page, home }) => {
  await home.sim({ silence: true });
  const requested: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/blocks')) requested.push(r.url()); });
  await login(page, home, 'viewer', { language: 'en' });
  await go(page, home, `/devices/${uid(22)}`);
  await go(page, home, `/network/record/${TEL}`);
  await page.waitForTimeout(400);
  expect(requested).toEqual([]);
  await go(page, home, '/network/wifi');
  await expect(page.getByRole('region', { name: 'Blocked' })).toContainText('Never saved');
  await expect(page.getByRole('button', { name: /^(Block|Unblock)/ })).toHaveCount(0);
});

test('línea de tiempo: la versión que se vio, sin autor y con enlace a su ficha', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/changes?type=version');
  const li = page.locator('li', { hasText: 'Se vio otra versión en Switch' });
  await li.locator('summary').click();
  await expect(li).toContainText('él no dice quién lo cambió');
  await li.getByRole('link', { name: 'Abrir su ficha' }).click();
  await expect(page).toHaveURL(new RegExp(uid(2)));
});

test('ficha: lo leído y lo escrito no se mezclan, historia por partes con su hueco; el lector no ve serie ni documentos', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, `/devices/${uid(2)}`);
  const f = page.locator('section', { has: page.getByRole('heading', { name: 'Ficha', exact: true }) });
  await expect(f).toContainText('15.2(7)E7 leída del equipo');
  await expect(f).toContainText('15.2(7)E6 escrita por admin');
  await expect(f).toContainText('No coinciden');
  await expect(f).toContainText('vence en 24 días');
  const a = f.getByRole('link', { name: /example\.com\/manual\.pdf/ });
  await expect(a).toHaveAttribute('rel', 'noopener noreferrer');
  await f.getByText('Cambios que se vieron').click();
  await expect(f.locator('details li')).toHaveCount(50);
  await expect(f.locator('details li').first()).toContainText(/entre .* y /);
  await f.getByRole('button', { name: 'Cargar más' }).click();
  await expect(f.locator('details li')).toHaveCount(60);
  await go(page, home, `/devices/${uid(12)}`);
  await expect(f).toContainText('No se sabe: Este equipo no se lee solo');
  await login(page, home, 'viewer');
  await go(page, home, `/devices/${uid(2)}`);
  await expect(f).toContainText('15.2(7)E7');
  await expect(f).not.toContainText(/EJ-SERIE|Manual|factura/);
  await expect(f.getByRole('button')).toHaveCount(0);
});

test('editar la ficha: etiquetas con teclado, enlace peligroso no pasa, y solo se manda lo que cambió', async ({ page, home }) => {
  await home.sim({ silence: true });
  const sent: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') sent.push(r.postDataJSON().changes); });
  await login(page, home);
  await go(page, home, `/devices/${uid(14)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog'), e = d.getByLabel('Agregar etiqueta');
  await e.fill('Sala');
  await page.keyboard.press('Enter'); // does not submit the form
  await expect(d.getByRole('button', { name: 'Quitar Sala' })).toBeVisible();
  await e.fill('SALA');
  await page.keyboard.press('Enter');
  await expect(d.getByRole('button', { name: /^Quitar Sala$/i })).toHaveCount(1);
  await page.keyboard.press('Backspace');
  await expect(d.getByRole('button', { name: 'Quitar Sala' })).toHaveCount(0);
  await d.getByRole('button', { name: 'Quitar entrada' }).click();
  await d.getByRole('button', { name: 'Agregar enlace o nota' }).click();
  await d.getByLabel('Título').fill('Manual');
  await d.getByLabel('Enlace', { exact: true }).last().fill('javascript:alert(1)');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d.getByRole('alert')).toContainText('empieza con https://');
  await d.getByLabel('Enlace', { exact: true }).last().fill('https://example.com/m');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  const { labels, documents, ...r } = sent[0];
  expect([labels, documents]).toEqual([['Vigilancia'], [{ title: 'Manual', type: 'link', value: 'https://example.com/m' }]]);
  for (const k of ['serial', 'purchase', 'warranty', 'softwareVersion']) expect(r).not.toHaveProperty(k);
});

test('si otro guardó antes y se toma lo suyo, regresar un dato a como estaba también se manda', async ({ page, home }) => {
  await home.sim({ silence: true });
  const sent: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') sent.push(r.postDataJSON().changes); });
  await login(page, home);
  await go(page, home, `/devices/${uid(14)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Notas').fill('mía');
  await page.evaluate(async (id) => { const e = await (await fetch(`/api/v1/devices/${id}`)).json(); await fetch(`/api/v1/devices/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, changes: { name: e.name, type: e.type, serial: 'B-OTRO' } }) }); }, uid(14));
  await d.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Usar lo guardado' }).click();
  await expect(d.getByLabel('Serie')).toHaveValue('B-OTRO');
  await d.getByLabel('Serie').fill('');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  expect(sent.at(-1).serial).toBe('');
});

test('equipos: filtro por todas las etiquetas elegidas, en la dirección; grupos sin repetir la cuenta; garantía por vencer desde Salud', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices?label=VIGILANCIA');
  await expect(page.getByText('4 equipos')).toBeVisible();
  await page.getByRole('button', { name: 'entrada', exact: true }).click();
  await expect(page.getByText('1 equipo', { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText('1 equipo', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'entrada', exact: true }).click();
  await page.getByLabel('Agrupar por etiqueta').check();
  await expect(page.getByText('4 equipos')).toBeVisible();
  await expect(page.getByRole('heading', { level: 2 })).toHaveText([/entrada 1/, /Vigilancia 4/]);
  await go(page, home, '/operations');
  await page.getByRole('link', { name: '2 garantías por vencer' }).click();
  await expect(page.getByText('2 equipos')).toBeVisible(); // 24 days and today; at 61 not
  await page.getByLabel('Garantía').selectOption('expired');
  await expect(page.locator('tbody tr')).toHaveText([/Impresora de tinta/]);
  await page.getByLabel('Buscar equipo').fill('zzz');
  await expect(page.locator('tbody')).toContainText('Ninguno coincide');
});

for (const language of ['es', 'en']) test(`${language}: bloqueados, ventana, ficha y filtros caben en 360 px y pasan AA`, async ({ page, home }) => {
  test.setTimeout(90_000);
  await home.sim({ silence: true });
  await page.setViewportSize({ width: 360, height: 740 });
  await login(page, home, 'admin', { language, reduceMotion: true });
  const checks = async (what: string) => {
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), what).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).exclude('[inert]').analyze()).violations.map((v) => `${what} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  };
  await go(page, home, '/network/wifi'); await page.waitForTimeout(900); await checks('wifi');
  await go(page, home, `/network/record/${TEL}`);
  await page.getByRole('button', { name: language === 'es' ? 'Bloquear en el Wi-Fi…' : 'Block on Wi-Fi…' }).click();
  await page.waitForTimeout(600); await checks('block');
  await go(page, home, `/devices/${uid(2)}`); await page.waitForTimeout(900); await checks('token');
  await page.getByRole('button', { name: language === 'es' ? 'Editar' : 'Edit' }).click(); await page.waitForTimeout(500); await checks('edit');
  await go(page, home, '/devices?label=sala&groups=label'); await page.waitForTimeout(700); await checks('devices');
});

test('cámara ONVIF: se ve como tal al editar y su flujo no se toca si no se cambia', async ({ page, home }) => {
  await home.sim({ silence: true });
  const sent: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') sent.push(r.postDataJSON().changes); });
  await page.route(`**/api/v1/devices/${uid(15)}`, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await r.fetch(), e = await x.json();
    await r.fulfill({ response: x, json: { ...e, streams: [{ type: 'onvif', channel: null, secret: 'set', port: 8080, profile: 'perfil_2' }] } });
  });
  await login(page, home);
  await go(page, home, `/devices/${uid(15)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.locator('select:has(option[value="tapo"]) option:checked')).toHaveText('Cámara ONVIF'); // the video select (the «Tipo» one also says «Cámara»)
  const video = d.locator('select:has(option[value="tapo"])');
  await video.selectOption('tapo'); // picks wrong and goes back without cancelling
  await video.selectOption('onvif');
  await expect(video.locator('option:checked')).toHaveText('Cámara ONVIF');
  await d.getByLabel('Notas').fill('Junto al portón');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  expect(sent[0]).toMatchObject({ notes: 'Junto al portón' });
  expect(sent[0]).not.toHaveProperty('streams');
});

test('lo leído por el agente de una PC dice de dónde salió', async ({ page, home }) => {
  await home.sim({ silence: true });
  await page.route(`**/api/v1/devices/${uid(8)}`, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await r.fetch(), e = await x.json();
    await r.fulfill({ response: x, json: { ...e, softwareReading: { os: 'Sistema de ejemplo', version: '11.2', serial: null, model: null, source: 'agent', first: new Date(Date.now() - 864e5).toISOString(), last: new Date(Date.now() - 6e4).toISOString() } } });
  });
  await login(page, home);
  await go(page, home, `/devices/${uid(8)}`);
  await expect(page.locator('small', { hasText: 'el agente de la computadora' }).first()).toBeVisible();
});
