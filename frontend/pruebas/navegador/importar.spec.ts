// Ponerlo al día, exportar e importar (contrato 1.15). La pantalla no instala nada; importar va en dos pasos: simulacro y luego aplicar con PIN.
import { readFileSync } from 'node:fs';
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

/** Exporta desde la pantalla y devuelve el archivo bajado. */
async function exportar(page: Page, boton = 'Exportar') {
  const baja = page.waitForEvent('download');
  await page.getByRole('button', { name: boton, exact: true }).click();
  const d = await baja;
  expect(d.suggestedFilename()).toMatch(/^tonatiuh-\d{4}-\d{2}-\d{2}\.json$/);
  return { nombre: d.suggestedFilename(), texto: readFileSync((await d.path())!, 'utf8') };
}
const subir = (page: Page, archivo: object, etiqueta = 'Elegir archivo') =>
  page.getByLabel(etiqueta).setInputFiles({ name: 'tonatiuh.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(archivo)) });

test('Acerca: desde cuándo corre y la versión nueva lista en la laptop, con sus cambios y pasos; no se instala desde aquí', async ({ page, casa }) => {
  await casa.sim({ silencio: true, disponible: { version: '2026.12.03-def5678abc', commit: 'def5678', contrato: '1.15.0', preparada: '2026-12-03T09:00:00Z', nueva: true, cambios: ['Se puede exportar e importar lo que escribiste'], pasos: ['Respalda antes la tarjeta'] } });
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/ajustes/acerca');
  await expect(page.locator('main')).toContainText('Corre desde');
  const nueva = page.getByRole('region', { name: 'Hay una versión nueva' });
  await expect(nueva).toContainText('2026.12.03-def5678abc');
  await expect(nueva).toContainText('Se puede exportar e importar lo que escribiste');
  await expect(nueva.getByRole('list', { name: 'Pasos a mano' })).toContainText('Respalda antes la tarjeta');
  await expect(nueva).toContainText('Se instala desde la laptop');
  await expect(nueva.getByRole('button')).toHaveCount(0); // la pantalla no instala nada
  await casa.sim({ disponible: { version: '2026.11.30-abc1234def', commit: 'abc1234', contrato: '1.14.0', preparada: '2026-11-30T09:00:00Z', nueva: false, cambios: [], pasos: [] } });
  await page.reload();
  await expect(page.locator('main')).toContainText('Nada nuevo en la laptop: tiene 2026.11.30-abc1234def');
  await expect(page.getByRole('region', { name: 'Hay una versión nueva' })).toHaveCount(0);
  await casa.sim({ disponible: null });
  await page.reload();
  await expect(page.locator('main')).toContainText('La laptop no ha dicho de ninguna versión');
});

test('exportar: un botón que descarga lo que escribió el dueño, sin secretos', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const { texto } = await exportar(page);
  const a = JSON.parse(texto);
  expect(a.formato).toBe(1);
  expect(a.datos.equipos.length).toBeGreaterThan(3);
  expect(texto).not.toMatch(/contrasena|hash/i);
});

test('importar: el simulacro dice qué agrega, cambia y quita; con conflicto no se aplica; sin él, con PIN, y dice dónde quedó lo de antes', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  const cuerpos: any[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().includes('/ajustes/importar')) cuerpos.push({ a: new URL(r.url()).pathname, q: new URL(r.url()).search, pin: r.headers()['x-pin'], ...r.postDataJSON() }); });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  const eqs = a.datos.equipos as any[];
  const quitado = eqs.find((x) => x.id === uid(8))!, otro = eqs.find((x) => x.interfaces.length)!;
  const cambiado = eqs.find((x) => x.id === uid(16))!;
  cambiado.notas = 'Ahora está en la sala';
  a.datos.equipos = eqs.filter((x) => x !== quitado);
  const nuevo = { ...structuredClone(otro), id: '0197a000-0000-7000-8000-00000000f001', nombre: 'Tableta nueva' };
  a.datos.equipos.push(nuevo);

  await subir(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(s.getByRole('list', { name: /^Agrega/ })).toContainText('Tableta nueva');
  await expect(s.getByRole('list', { name: /^Cambia/ })).toContainText(cambiado.nombre);
  await expect(s.getByRole('list', { name: /^Cambia/ })).toContainText('notas');
  await expect(s.getByRole('list', { name: /^Quita/ })).toContainText(quitado.nombre);
  await expect(s).toContainText('se retiran con su historia');
  await expect(s.getByRole('list', { name: /^Conflictos/ })).toContainText(`ya es de «${otro.nombre}»`);
  await expect(s.getByRole('button', { name: 'Importar' })).toBeDisabled();
  await expect(s).toContainText('Con conflictos no se puede importar');
  expect(cuerpos.filter((c) => c.a.endsWith('/simulacro'))).toHaveLength(1);

  // Sin el conflicto: la tableta trae su propia MAC.
  nuevo.interfaces = nuevo.interfaces.map((i: any) => ({ ...i, id: '0197a000-0000-7000-8000-00000000f003', mac: '00:00:5e:00:53:f1' }));
  await subir(page, a);
  await expect(s.getByRole('list', { name: /^Conflictos/ })).toHaveCount(0);
  expect(a.datos.programadas.length).toBeGreaterThan(0);
  const prog = s.getByLabel(/Traer también/);
  await expect(prog).not.toBeChecked();
  // La bandera cambia lo que haría: se vuelve a simular con ella, y se aplica con la huella de ese simulacro.
  const otra = page.waitForResponse((x) => x.url().includes('/simulacro?programadas=true'));
  await prog.check();
  const huella = (await (await otra).json()).huella;
  await expect(prog).toBeChecked();
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('datos/importaciones');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  await expect(d).toHaveCount(0);
  const hecho = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(hecho).toContainText(/antes-[0-9TZ-]+\.json/);
  await expect(hecho).toContainText('importarlo lo deja como estaba');
  const ap = cuerpos.find((c) => c.a === '/api/v1/ajustes/importar')!;
  expect(ap.pin).toBe('1234');
  expect(ap.huella).toMatch(/^[0-9a-f]{64}$/);
  expect(ap.programadas).toBe(true);
  expect(ap.huella).toBe(huella);
  expect(ap.archivo.datos.equipos).toHaveLength(a.datos.equipos.length);
});

test('importar: los avisos de lo hecho se quedan junto al resultado (lo de antes pasa de 8 MB)', async ({ page, casa }) => {
  await casa.sim({ silencio: true, antesGrande: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  await subir(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(s).toContainText('El archivo es igual a lo de hoy');
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  const hecho = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(hecho).toContainText('Lo de antes pasa de 8 MB: se guardó, pero no se podría volver a importar');
});

test('revisión: si el simulacro con programadas falla, la casilla dice lo que vale; un 409 «cambio» vuelve a simular; mientras simula no se elige otro archivo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  const resultado = page.locator('.hecho[role="status"]'), aviso = page.getByRole('region', { name: 'Importar' }).getByRole('alert');
  await expect(resultado).toHaveCount(1); // las regiones vivas están montadas antes de que digan algo
  // Lento a propósito: mientras simula, el archivo no se cambia y el botón lo dice.
  let suelta = () => {};
  await page.route('**/ajustes/importar/simulacro*', async (r) => { await new Promise<void>((v) => (suelta = v)); await r.continue(); });
  await subir(page, a);
  await expect(page.getByLabel('Elegir archivo')).toBeDisabled();
  suelta();
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(page.getByLabel('Elegir archivo')).toBeEnabled();
  const prog = s.getByLabel(/Traer también/);
  await prog.check();
  await expect(s.getByRole('button', { name: 'Simulando…' })).toBeDisabled();
  suelta();
  await expect(prog).toBeChecked();
  await page.unroute('**/ajustes/importar/simulacro*');
  // Falla al quitarla: la casilla regresa a lo que dice el simulacro vigente.
  await casa.sim({ fallar: { simularImportacion: [503, 'no_disponible', 'El núcleo no contestó'] } });
  await prog.click(); // uncheck() exige que se quede quitada, y aquí regresa a propósito
  await expect(aviso).toContainText('El núcleo no contestó');
  await expect(prog).toBeChecked();
  await casa.sim({ fallar: {} });
  // 409 «cambio»: se cierra el PIN, se vuelve a simular con la misma bandera y se puede importar.
  await casa.sim({ cambioImportar: true });
  const otra = page.waitForRequest((r) => r.url().includes('/simulacro?programadas=true'));
  await s.getByRole('button', { name: 'Importar' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Importar' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await otra;
  await expect(aviso).toContainText('Algo cambió desde el simulacro');
  await expect(aviso).not.toContainText('El núcleo no contestó');
  await expect(prog).toBeChecked();
  await s.getByRole('button', { name: 'Importar' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Importar' }).click();
  await expect(resultado).toContainText('Importado');
  await expect(resultado).toBeFocused();
});

test('revisión: con conflictos, el botón de importar dice por qué en su descripción', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  const otro = a.datos.equipos.find((x: any) => x.interfaces.length);
  a.datos.equipos.push({ ...otro, id: '0197a000-0000-7000-8000-00000000f001', nombre: 'Copia' });
  await subir(page, a);
  const b = page.getByRole('region', { name: 'Lo que haría' }).getByRole('button', { name: 'Importar' });
  await expect(b).toBeDisabled();
  await expect(b).toHaveAccessibleDescription(/Con conflictos no se puede importar/);
});

test('importar: uno más nuevo, uno que no es exportación y uno que no es JSON se dicen sin simular', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const aviso = page.getByRole('region', { name: 'Importar' }).getByRole('alert');
  await subir(page, { formato: 2, tonatiuh: { version: '9.0.0' } });
  await expect(aviso).toContainText('más nueva que esta');
  await subir(page, { formato: 1 });
  await expect(aviso).toContainText('No es un archivo exportado de Tonatiuh');
  await page.getByLabel('Elegir archivo').setInputFiles({ name: 'x.json', mimeType: 'application/json', buffer: Buffer.from('{ no') });
  await expect(aviso).toContainText('No es un archivo exportado de Tonatiuh');
  await expect(page.getByRole('region', { name: 'Lo que haría' })).toHaveCount(0);
});

test('exportar e importar están en Ajustes para el admin; el lector no los ve', async ({ page, casa, browser }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes');
  await page.getByRole('link', { name: 'Exportar e importar' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Exportar e importar');
  page = await browser.newPage();
  await entrar(page, casa, 'lector');
  await ir(page, casa, '/ajustes');
  await expect(page.getByRole('link', { name: 'Exportar e importar' })).toHaveCount(0);
});

for (const idioma of ['es', 'en']) test(`${idioma}: Acerca con versión nueva e importar con simulacro caben en 360 px y pasan AA`, async ({ page, casa }) => {
  await casa.sim({ silencio: true, disponible: { version: '2026.12.03-def5678abc', commit: 'def5678', contrato: '1.15.0', preparada: '2026-12-03T09:00:00Z', nueva: true, cambios: ['Se puede exportar e importar lo que escribiste'], pasos: ['Respalda antes la tarjeta'] } });
  await page.setViewportSize({ width: 360, height: 800 });
  await entrar(page, casa, 'admin', { idioma });
  const revisa = async () => {
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished))); // que no mida a medio aparecer
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
    const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
    expect(r.violations.map((v) => v.id)).toEqual([]);
  };
  await ir(page, casa, '/ajustes/acerca');
  await page.locator('section.nueva').waitFor();
  await revisa();
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page, idioma === 'es' ? 'Exportar' : 'Export')).texto);
  a.datos.equipos[0].notas = 'otra';
  a.datos.equipos.push({ ...structuredClone(a.datos.equipos[1]), id: '0197a000-0000-7000-8000-00000000f001', nombre: 'Tableta nueva' });
  await subir(page, a, idioma === 'es' ? 'Elegir archivo' : 'Choose file');
  await page.locator('section.simulacro').waitFor();
  await revisa();
});

test('1.16: con programadas, el simulacro dice cada una (acción, puerto, cuándo, su aviso) y cómo entra; las de aviso quedan por confirmar y el resultado lleva a Programadas', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  a.datos.programadas = [...(a.datos.programadas ?? []), { ...a.datos.programadas[0], id: uid(977), accion: 'poe_reiniciar', puerto: 'Gi0/7', cuando: { tipo: 'semanal', hora: '04:30', dias: ['sabado'] } }, { ...a.datos.programadas[0], id: uid(978), puerto: 'Gi0/9' }];
  await subir(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await s.getByLabel(/Traer también/).check();
  const nueva = s.locator('li', { hasText: 'Gi0/7' });
  await expect(nueva).toContainText('Reiniciar PoE');
  await expect(nueva).toContainText('Cada sábado, 04:30');
  await expect(nueva).toContainText('entra activa');
  const conAviso = s.locator('li', { hasText: 'Gi0/9' }).first();
  await expect(conAviso).toContainText('Deja sin red a AP Norte');
  await expect(conAviso).toContainText('entra por confirmar');
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  const hecho = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(hecho).toContainText(/entran? desactivadas? y se confirman? con PIN en Programadas/);
  await expect(hecho.getByRole('link', { name: 'Ir a Programadas' })).toHaveAttribute('href', '/red/programados');
});

test('1.16: con dos switches, cada programada del simulacro dice de cuál es', async ({ page, casa }) => {
  await casa.sim({ silencio: true, switches: true });
  await entrar(page, casa);
  await ir(page, casa, '/ajustes/importar');
  const a = JSON.parse((await exportar(page)).texto);
  a.datos.programadas = [{ ...a.datos.programadas[0], id: uid(979), switch: 'sotano', accion: 'poe_reiniciar', puerto: 'Gi0/7', cuando: { tipo: 'semanal', hora: '04:30', dias: ['sabado'] } }];
  await subir(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await s.getByLabel(/Traer también/).check();
  await expect(s.locator('li', { hasText: 'Gi0/7' })).toContainText("sotano Gi0/7");
});
