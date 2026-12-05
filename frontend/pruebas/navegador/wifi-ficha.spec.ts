// Bloquear en el Wi-Fi (contrato 1.9) y ficha de equipo (1.10).
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

const TEL = '00:00:5e:00:53:16', SIN = '00:00:5e:00:53:5a', IPAD = '00:00:5e:00:53:18';
const blo = (p: Page) => p.getByRole('region', { name: 'Bloqueados' });
const abre = async (p: Page, casa: any, mac: string) => { await ir(p, casa, `/red/expediente/${mac}`); await p.getByRole('button', { name: 'Bloquear en el Wi-Fi…' }).click(); return p.getByRole('dialog'); };
const llena = async (d: ReturnType<Page['getByRole']>, nombre: RegExp, escribe: string) => { await d.getByRole('checkbox', { name: /Lo leí/ }).check(); await d.getByLabel('Motivo').fill('Se perdió en el camión'); await d.getByLabel(nombre).fill(escribe); await d.getByLabel('PIN').fill('1234'); };

test('bloquear: dice a quién y qué no alcanza, pide leerlo, motivo, nombre y PIN; acaba al leer la lista', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const mandados: any[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/red/wifi/bloqueos')) mandados.push({ ...r.postDataJSON(), pin: r.headers()['x-pin'] }); });
  await entrar(page, casa);
  const d = await abre(page, casa, TEL);
  await expect(d.getByRole('heading')).toHaveText('Bloquear en el Wi-Fi: Teléfono A');
  await expect(d).toContainText(TEL);
  await expect(d.locator('.fuerte')).toContainText('puede volver a entrar con otra'); // MAC privada
  const b = d.getByRole('button', { name: 'Bloquear', exact: true });
  await expect(b).toBeDisabled();
  await llena(d, /Escribe «Teléfono A»/, 'teléfono b');
  await expect(b).toBeDisabled(); // no es su nombre
  await d.getByLabel(/Escribe «Teléfono A»/).fill('teléfono a');
  await d.getByLabel('PIN').fill('9999');
  await b.click();
  await expect(d.getByRole('alert')).toHaveText('Ese PIN no es');
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await d.getByLabel('PIN').fill('1234');
  await b.click();
  await expect(d).toHaveCount(0);
  await expect(page.locator('.curso')).toContainText('Bloquear en el Wi-Fi: Teléfono A');
  await expect(page.locator('.curso .caja.hecha')).toContainText('Bloqueado: está en la lista del controlador');
  expect(mandados.at(-1)).toEqual({ accion: 'bloquear', mac: TEL, nombre: 'Teléfono A', motivo: 'Se perdió en el camión', confirmado: true, pin: '1234' });
  await ir(page, casa, '/red/wifi');
  await expect(blo(page).locator('li', { hasText: 'Teléfono A' })).toContainText('Se perdió en el camión');
  await expect(page.locator('tr', { hasText: 'Teléfono A' }).locator('.chip')).toHaveText('Bloqueado');
});

test('sin nombre se confirma con los últimos 4 de la MAC; si cambió de nombre se vuelve a empezar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  const d = await abre(page, casa, SIN);
  await expect(d.getByRole('heading')).toContainText('Aparato sin identificar');
  await llena(d, /últimos 4 de la MAC \(53:5a\)/, '535A');
  await casa.sim({ bloqueo: { nombre: 'Laptop de visita' } });
  await d.getByRole('button', { name: 'Bloquear', exact: true }).click();
  await expect(d.getByRole('alert')).toContainText('Su nombre ya no es ese: vuelve a mirar a quién es. Ahora es Laptop de visita.');
  await expect(d.getByRole('checkbox', { name: /Lo leí/ })).not.toBeChecked();
  await expect(d.getByLabel(/Escribe «Laptop de visita»/)).toHaveValue('');
});

test('lo que no se puede lo dice: intocable, de la red y sin cupo; por cable avisa que no lo saca', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  let d = await abre(page, casa, IPAD);
  await expect(d.getByRole('status')).toContainText('«iPad» (00:00:5e:00:53:18) es intocable: no se bloquea');
  await expect(d.getByLabel('PIN')).toHaveCount(0);
  await d.getByRole('button', { name: 'Cerrar' }).click();
  await ir(page, casa, `/equipos/${uid(2)}`);
  await page.getByRole('button', { name: 'Bloquear en el Wi-Fi…' }).click();
  await expect(page.getByRole('dialog')).toContainText('«Switch» es parte de la red');
  d = await abre(page, casa, '00:00:5e:00:53:0c'); // la televisión, por cable
  await expect(d.locator('.fuerte')).toContainText('Ahora entra por Gi0/6: bloquearlo no lo saca de ahí');
  await casa.sim({ bloqueo: { quedan: 0 } });
  await llena(d, /Escribe «Televisión»/, 'Televisión');
  await d.getByRole('button', { name: 'Bloquear', exact: true }).click();
  await expect(d.getByRole('alert')).toContainText('A lo más 5 bloqueos por hora');
});

test('desbloquear: solo lo puesto a mano, con PIN; si se corta, no se sabe cómo quedó', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const li = (t: string) => blo(page).locator('.lista > li', { hasText: t });
  await expect(li('00:00:5e:00:53:5d')).toContainText('Lo excluyó el controlador solo');
  await expect(li('00:00:5e:00:53:5d').getByRole('button')).toHaveCount(0);
  await expect(li('00:00:5e:00:53:5c')).toContainText('El controlador dice: «puesta en consola»');
  const d = page.getByRole('dialog');
  await li('00:00:5e:00:53:5c').getByRole('button').click();
  await expect(d).toContainText('No lo puso Tonatiuh');
  await casa.sim({ bloqueo: { revisar: true } });
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Desbloquear' }).click();
  await expect(page.locator('.curso .caja.atiende')).toContainText('no se sabe cómo quedó');
  await page.getByRole('button', { name: 'Quitar aviso' }).click();
  await casa.sim({ bloqueo: { revisar: false } });
  await li('Tableta ejemplo').getByRole('button').click();
  await expect(d).not.toContainText('No lo puso Tonatiuh');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Desbloquear' }).click();
  await expect(li('Tableta ejemplo')).toHaveCount(0);
  await expect(page.locator('.curso .caja.hecha')).toContainText('ya no está en la lista');
});

test('estados: sin configurar dice qué falta y no ofrece nada; lista nula no es «ninguno»; huella cambiada', async ({ page, casa }) => {
  await casa.sim({ silencio: true, bloqueo: { estado: 'no_configurado' } });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(blo(page)).toContainText('Falta en el servidor: la llave, la huella del controlador y la lista de intocables.');
  await expect(page.getByRole('button', { name: /^(Bloquear|Desbloquear)/ })).toHaveCount(0);
  await expect(blo(page)).not.toContainText('Nadie está bloqueado');
  await expect((await abre(page, casa, TEL)).getByRole('status')).toContainText('no está configurado en el ejecutor');
  await casa.sim({ bloqueo: { estado: 'no_contesta', nunca: true } });
  await ir(page, casa, '/red/wifi');
  await expect(blo(page)).toContainText('No se sabe a quién bloquea');
  await expect(blo(page)).not.toContainText('Nadie está bloqueado');
  await casa.sim({ bloqueo: { estado: 'huella', nunca: false } });
  await page.getByRole('button', { name: 'Leer otra vez' }).click();
  await expect(blo(page)).toContainText('No es el controlador que se conocía');
  await expect(blo(page)).toContainText(/Leída hace 1 h \d+ min/);
  for (const b of await blo(page).getByRole('button', { name: /^Desbloquear/ }).all()) await expect(b).toBeDisabled();
});

test('si el controlador tarda, lo dice y se completa solo al llegar la lista', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  let tarda = true;
  await page.route(/\/red\/wifi\/bloqueos(\/[0-9a-f%:A-F]+)?$/, (r) => (tarda && r.request().method() === 'GET' ? r.fulfill({ status: 503, json: { codigo: 'sin_datos', mensaje: 'Todavía se está leyendo', idPeticion: '-' } }) : r.fallback()));
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  await expect(blo(page)).toContainText('Todavía se está leyendo');
  const d = await abre(page, casa, TEL);
  await expect(d.getByRole('alert')).toHaveText('Todavía se está leyendo');
  tarda = false;
  await casa.sim({ evento: 'inventario', datos: { objeto: 'bloqueos', id: '', revision: 1 } });
  await expect(d.getByRole('checkbox', { name: /Lo leí/ })).toBeVisible();
  await expect(d.getByRole('alert')).toHaveCount(0);
  tarda = true;
  await ir(page, casa, '/red/wifi');
  await expect(blo(page)).toContainText('Todavía se está leyendo');
  tarda = false;
  // La página recién cargada abre su conexión en vivo al rato: un evento mandado antes no le llega. Se reenvía hasta que llega.
  let revision = 2;
  await expect(async () => { await casa.sim({ evento: 'inventario', datos: { objeto: 'bloqueos', id: '', revision: revision++ } }); await expect(blo(page).locator('.lista > li', { hasText: 'Tableta ejemplo' })).toBeVisible({ timeout: 1000 }); }).toPass();
});

test('los avisos generales salen siempre, aunque los de la MAC vengan vacíos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route(/\/red\/wifi\/bloqueos\/[0-9a-f%:A-F]+$/, async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, avisos: [], textos: {} } }); });
  await entrar(page, casa);
  const d = await abre(page, casa, TEL);
  await expect(d).toContainText('Nunca se guarda en el controlador: si se reinicia, puede perderse');
  await expect(d).toContainText('Solo alcanza a los AP de este controlador: no a lo que entra por cable o por otro router');
});

test('en la lista de clientes: lo puesto a mano se marca y se desbloquea ahí; lo que excluyó el controlador se dice distinto y no se ofrece', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  // Recién bloqueados: el controlador todavía los enseña un momento.
  await page.route('**/api/v1/red/wifi/clientes', async (r) => { const l = await (await r.fetch()).json(); await r.fulfill({ json: [...l, ...[[94, 'Tableta ejemplo'], [93, null]].map(([n, nombre]) => ({ ...l[1], mac: `00:00:5e:00:53:${(n as number).toString(16)}`, equipo: null, nombre, ip: `192.0.2.${70 + (n as number)}` }))] }); });
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const fila = (t: string) => page.locator('tbody tr', { hasText: t });
  await expect(fila('192.0.2.163').locator('.chip')).toHaveText('Excluido por el controlador');
  await expect(fila('192.0.2.163').getByRole('button', { name: /bloquear/i })).toHaveCount(0); // la ficha Wi-Fi (1.17) sí se ofrece
  await expect(fila('Tableta ejemplo').locator('.chip')).toHaveText('Bloqueado');
  await fila('Tableta ejemplo').getByRole('button', { name: /^Desbloquear/ }).click();
  await expect(page.getByRole('dialog')).toContainText('Podrá volver a entrar');
});

test('un lector ve la lista y no manda; mirar una ficha no le pregunta nada al controlador', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const pedidas: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/bloqueos')) pedidas.push(r.url()); });
  await entrar(page, casa, 'lector', { idioma: 'en' });
  await ir(page, casa, `/equipos/${uid(22)}`);
  await ir(page, casa, `/red/expediente/${TEL}`);
  await page.waitForTimeout(400);
  expect(pedidas).toEqual([]);
  await ir(page, casa, '/red/wifi');
  await expect(page.getByRole('region', { name: 'Blocked' })).toContainText('Never saved');
  await expect(page.getByRole('button', { name: /^(Block|Unblock)/ })).toHaveCount(0);
});

test('línea de tiempo: la versión que se vio, sin autor y con enlace a su ficha', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/cambios?tipo=version');
  const li = page.locator('li', { hasText: 'Se vio otra versión en Switch' });
  await li.locator('summary').click();
  await expect(li).toContainText('él no dice quién lo cambió');
  await li.getByRole('link', { name: 'Abrir su ficha' }).click();
  await expect(page).toHaveURL(new RegExp(uid(2)));
});

test('ficha: lo leído y lo escrito no se mezclan, historia por partes con su hueco; el lector no ve serie ni documentos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(2)}`);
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
  await ir(page, casa, `/equipos/${uid(12)}`);
  await expect(f).toContainText('No se sabe: Este equipo no se lee solo');
  await entrar(page, casa, 'lector');
  await ir(page, casa, `/equipos/${uid(2)}`);
  await expect(f).toContainText('15.2(7)E7');
  await expect(f).not.toContainText(/EJ-SERIE|Manual|factura/);
  await expect(f.getByRole('button')).toHaveCount(0);
});

test('editar la ficha: etiquetas con teclado, enlace peligroso no pasa, y solo se manda lo que cambió', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const mandados: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') mandados.push(r.postDataJSON().cambios); });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog'), e = d.getByLabel('Agregar etiqueta');
  await e.fill('Sala');
  await page.keyboard.press('Enter'); // no guarda el formulario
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
  const { etiquetas, documentos, ...r } = mandados[0];
  expect([etiquetas, documentos]).toEqual([['Vigilancia'], [{ titulo: 'Manual', tipo: 'enlace', valor: 'https://example.com/m' }]]);
  for (const k of ['serie', 'compra', 'garantia', 'softwareVersion']) expect(r).not.toHaveProperty(k);
});

test('si otro guardó antes y se toma lo suyo, regresar un dato a como estaba también se manda', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const mandados: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') mandados.push(r.postDataJSON().cambios); });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Notas').fill('mía');
  await page.evaluate(async (id) => { const e = await (await fetch(`/api/v1/equipos/${id}`)).json(); await fetch(`/api/v1/equipos/${id}`, { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, serie: 'B-OTRO' } }) }); }, uid(14));
  await d.getByRole('button', { name: 'Guardar' }).click();
  await d.getByRole('button', { name: 'Usar lo guardado' }).click();
  await expect(d.getByLabel('Serie')).toHaveValue('B-OTRO');
  await d.getByLabel('Serie').fill('');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  expect(mandados.at(-1).serie).toBe('');
});

test('equipos: filtro por todas las etiquetas elegidas, en la dirección; grupos sin repetir la cuenta; garantía por vencer desde Salud', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos?etiqueta=VIGILANCIA');
  await expect(page.getByText('4 equipos')).toBeVisible();
  await page.getByRole('button', { name: 'entrada', exact: true }).click();
  await expect(page.getByText('1 equipo', { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText('1 equipo', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'entrada', exact: true }).click();
  await page.getByLabel('Agrupar por etiqueta').check();
  await expect(page.getByText('4 equipos')).toBeVisible();
  await expect(page.getByRole('heading', { level: 2 })).toHaveText([/entrada 1/, /Vigilancia 4/]);
  await ir(page, casa, '/operacion');
  await page.getByRole('link', { name: '2 garantías por vencer' }).click();
  await expect(page.getByText('2 equipos')).toBeVisible(); // 24 días y hoy; a 61 no
  await page.getByLabel('Garantía').selectOption('vencida');
  await expect(page.locator('tbody tr')).toHaveText([/Impresora de tinta/]);
  await page.getByLabel('Buscar equipo').fill('zzz');
  await expect(page.locator('tbody')).toContainText('Ninguno coincide');
});

for (const idioma of ['es', 'en']) test(`${idioma}: bloqueados, ventana, ficha y filtros caben en 360 px y pasan AA`, async ({ page, casa }) => {
  test.setTimeout(90_000);
  await casa.sim({ silencio: true });
  await page.setViewportSize({ width: 360, height: 740 });
  await entrar(page, casa, 'admin', { idioma, reducirMovimiento: true });
  const revisa = async (que: string) => {
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), que).toBeLessThanOrEqual(0);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).exclude('[inert]').analyze()).violations.map((v) => `${que} ${v.id} ${v.nodes[0]?.target}`)).toEqual([]);
  };
  await ir(page, casa, '/red/wifi'); await page.waitForTimeout(900); await revisa('wifi');
  await ir(page, casa, `/red/expediente/${TEL}`);
  await page.getByRole('button', { name: idioma === 'es' ? 'Bloquear en el Wi-Fi…' : 'Block on Wi-Fi…' }).click();
  await page.waitForTimeout(600); await revisa('bloquear');
  await ir(page, casa, `/equipos/${uid(2)}`); await page.waitForTimeout(900); await revisa('ficha');
  await page.getByRole('button', { name: idioma === 'es' ? 'Editar' : 'Edit' }).click(); await page.waitForTimeout(500); await revisa('editar');
  await ir(page, casa, '/equipos?etiqueta=sala&agrupa=etiqueta'); await page.waitForTimeout(700); await revisa('equipos');
});

test('cámara ONVIF (1.13): se ve como tal al editar y su flujo no se toca si no se cambia', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const mandados: any[] = [];
  page.on('request', (r) => { if (r.method() === 'PATCH') mandados.push(r.postDataJSON().cambios); });
  await page.route(`**/api/v1/equipos/${uid(15)}`, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await r.fetch(), e = await x.json();
    await r.fulfill({ response: x, json: { ...e, flujos: [{ tipo: 'onvif', canal: null, secreto: 'puesto', puerto: 8080, perfil: 'perfil_2' }] } });
  });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(15)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.locator('select:has(option[value="tapo"]) option:checked')).toHaveText('Cámara ONVIF'); // el select del video (el de «Tipo» también dice «Cámara»)
  const video = d.locator('select:has(option[value="tapo"])');
  await video.selectOption('tapo'); // se equivoca y regresa sin cancelar
  await video.selectOption('onvif');
  await expect(video.locator('option:checked')).toHaveText('Cámara ONVIF');
  await d.getByLabel('Notas').fill('Junto al portón');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d).toHaveCount(0);
  expect(mandados[0]).toMatchObject({ notas: 'Junto al portón' });
  expect(mandados[0]).not.toHaveProperty('flujos');
});

test('lo leído por el agente de una PC (1.14) dice de dónde salió', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await page.route(`**/api/v1/equipos/${uid(8)}`, async (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    const x = await r.fetch(), e = await x.json();
    await r.fulfill({ response: x, json: { ...e, softwareLeido: { so: 'Sistema de ejemplo', version: '11.2', serie: null, modelo: null, fuente: 'agente', primera: new Date(Date.now() - 864e5).toISOString(), ultima: new Date(Date.now() - 6e4).toISOString() } } });
  });
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(8)}`);
  await expect(page.locator('small', { hasText: 'el agente de la computadora' }).first()).toBeVisible();
});
