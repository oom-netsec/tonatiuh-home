// Updating, exporting and importing. The screen installs nothing; importing takes two steps: dry run and then apply with a PIN.
import { readFileSync } from 'node:fs';
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

/** Exports from the screen and returns the downloaded file. */
async function exportValue(page: Page, button = 'Exportar') {
  const low = page.waitForEvent('download');
  await page.getByRole('button', { name: button, exact: true }).click();
  const d = await low;
  expect(d.suggestedFilename()).toMatch(/^tonatiuh-\d{4}-\d{2}-\d{2}\.json$/);
  return { name: d.suggestedFilename(), text: readFileSync((await d.path())!, 'utf8') };
}
const upload = (page: Page, file: object, label = 'Elegir archivo') =>
  page.getByLabel(label).setInputFiles({ name: 'tonatiuh.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)) });

test('Acerca: desde cuándo corre y la versión nueva lista en la laptop, con sus cambios y pasos; no se instala desde aquí', async ({ page, home }) => {
  await home.sim({ silence: true, available: { version: '2026.12.03-def5678abc', commit: 'def5678', contract: '1.15.0', prepared: '2026-12-03T09:00:00Z', new: true, changes: ['Se puede exportar e importar lo que escribiste'], steps: ['Respalda antes la tarjeta'] } });
  await login(page, home, 'viewer');
  await go(page, home, '/settings/about');
  await expect(page.locator('main')).toContainText('Corre desde');
  const fresh = page.getByRole('region', { name: 'Hay una versión nueva' });
  await expect(fresh).toContainText('2026.12.03-def5678abc');
  await expect(fresh).toContainText('Se puede exportar e importar lo que escribiste');
  await expect(fresh.getByRole('list', { name: 'Pasos a mano' })).toContainText('Respalda antes la tarjeta');
  await expect(fresh).toContainText('Se instala desde la laptop');
  await expect(fresh.getByRole('button')).toHaveCount(0); // the screen installs nothing
  await home.sim({ available: { version: '2026.11.30-abc1234def', commit: 'abc1234', contract: '1.14.0', prepared: '2026-11-30T09:00:00Z', new: false, changes: [], steps: [] } });
  await page.reload();
  await expect(page.locator('main')).toContainText('Nada nuevo en la laptop: tiene 2026.11.30-abc1234def');
  await expect(page.getByRole('region', { name: 'Hay una versión nueva' })).toHaveCount(0);
  await home.sim({ available: null });
  await page.reload();
  await expect(page.locator('main')).toContainText('La laptop no ha dicho de ninguna versión');
});

test('exportar: un botón que descarga lo que escribió el dueño, sin secretos', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const { text } = await exportValue(page);
  const a = JSON.parse(text);
  expect(a.format).toBe(2); // 2 since 0.4 (English names)
  expect(a.data.devices.length).toBeGreaterThan(3);
  expect(text).not.toMatch(/contrasena|hash/i);
});

test('importar: el simulacro dice qué agrega, cambia y quita; con conflicto no se aplica; sin él, con PIN, y dice dónde quedó lo de antes', async ({ page, home }) => {
  await home.sim({ silence: true });
  const bodies: any[] = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().includes('/settings/import')) bodies.push({ a: new URL(r.url()).pathname, q: new URL(r.url()).search, pin: r.headers()['x-pin'], ...r.postDataJSON() }); });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  const devs = a.data.devices as any[];
  const removed = devs.find((x) => x.id === uid(8))!, another = devs.find((x) => x.interfaces.length)!;
  const changed = devs.find((x) => x.id === uid(16))!;
  changed.notes = 'Ahora está en la sala';
  a.data.devices = devs.filter((x) => x !== removed);
  const fresh = { ...structuredClone(another), id: '0197a000-0000-7000-8000-00000000f001', name: 'Tableta nueva' };
  a.data.devices.push(fresh);

  await upload(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(s.getByRole('list', { name: /^Agrega/ })).toContainText('Tableta nueva');
  await expect(s.getByRole('list', { name: /^Cambia/ })).toContainText(changed.name);
  await expect(s.getByRole('list', { name: /^Cambia/ })).toContainText('notes');
  await expect(s.getByRole('list', { name: /^Quita/ })).toContainText(removed.name);
  await expect(s).toContainText('se retiran con su historia');
  await expect(s.getByRole('list', { name: /^Conflictos/ })).toContainText(`ya es de «${another.name}»`);
  await expect(s.getByRole('button', { name: 'Importar' })).toBeDisabled();
  await expect(s).toContainText('Con conflictos no se puede importar');
  expect(bodies.filter((c) => c.a.endsWith('/dryRun'))).toHaveLength(1);

  // Without the conflict: the tablet brings its own MAC.
  fresh.interfaces = fresh.interfaces.map((i: any) => ({ ...i, id: '0197a000-0000-7000-8000-00000000f003', mac: '00:00:5e:00:53:f1' }));
  await upload(page, a);
  await expect(s.getByRole('list', { name: /^Conflictos/ })).toHaveCount(0);
  expect(a.data.scheduledChanges.length).toBeGreaterThan(0);
  const prog = s.getByLabel(/Traer también/);
  await expect(prog).not.toBeChecked();
  // The flag changes what it would do: it simulates again with it, and applies with that dry run's fingerprint.
  const other = page.waitForResponse((x) => x.url().includes('/dryRun?scheduledChanges=true'));
  await prog.check();
  const fingerprint = (await (await other).json()).fingerprint;
  await expect(prog).toBeChecked();
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await expect(d).toContainText('datos/importaciones');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  await expect(d).toHaveCount(0);
  const done = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(done).toContainText(/antes-[0-9TZ-]+\.json/);
  await expect(done).toContainText('importarlo lo deja como estaba');
  const ap = bodies.find((c) => c.a === '/api/v1/settings/import')!;
  expect(ap.pin).toBe('1234');
  expect(ap.fingerprint).toMatch(/^[0-9a-f]{64}$/);
  expect(ap.scheduledChanges).toBe(true);
  expect(ap.fingerprint).toBe(fingerprint);
  expect(ap.file.data.devices).toHaveLength(a.data.devices.length);
});

test('importar: los avisos de lo hecho se quedan junto al resultado (lo de antes pasa de 8 MB)', async ({ page, home }) => {
  await home.sim({ silence: true, largeBefore: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  await upload(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(s).toContainText('El archivo es igual a lo de hoy');
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  const done = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(done).toContainText('Lo de antes pasa de 8 MB: se guardó, pero no se podría volver a importar');
});

test('revisión: si el simulacro con programadas falla, la casilla dice lo que vale; un 409 «cambio» vuelve a simular; mientras simula no se elige otro archivo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  const result = page.locator('.done[role="status"]'), warning = page.getByRole('region', { name: 'Importar' }).getByRole('alert');
  await expect(result).toHaveCount(1); // the live regions are mounted before they say anything
  // Slow on purpose: while it simulates, the file is not changed and the button says so.
  let loose = () => {};
  await page.route('**/settings/import/dryRun*', async (r) => { await new Promise<void>((v) => (loose = v)); await r.continue(); });
  await upload(page, a);
  await expect(page.getByLabel('Elegir archivo')).toBeDisabled();
  loose();
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await expect(page.getByLabel('Elegir archivo')).toBeEnabled();
  const prog = s.getByLabel(/Traer también/);
  await prog.check();
  await expect(s.getByRole('button', { name: 'Simulando…' })).toBeDisabled();
  loose();
  await expect(prog).toBeChecked();
  await page.unroute('**/settings/import/dryRun*');
  // Fails on removal: the checkbox goes back to what the current dry run says.
  await home.sim({ fail: { simulateImport: [503, 'unavailable', 'El núcleo no contestó'] } });
  await prog.click(); // uncheck() requires it to stay unchecked, and here it goes back on purpose
  await expect(warning).toContainText('El núcleo no contestó');
  await expect(prog).toBeChecked();
  await home.sim({ fail: {} });
  // 409 «cambio»: the PIN closes, it simulates again with the same flag and can import.
  await home.sim({ importChange: true });
  const other = page.waitForRequest((r) => r.url().includes('/dryRun?scheduledChanges=true'));
  await s.getByRole('button', { name: 'Importar' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Importar' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await other;
  await expect(warning).toContainText('Algo cambió desde el simulacro');
  await expect(warning).not.toContainText('El núcleo no contestó');
  await expect(prog).toBeChecked();
  await s.getByRole('button', { name: 'Importar' }).click();
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Importar' }).click();
  await expect(result).toContainText('Importado');
  await expect(result).toBeFocused();
});

test('revisión: con conflictos, el botón de importar dice por qué en su descripción', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  const another = a.data.devices.find((x: any) => x.interfaces.length);
  a.data.devices.push({ ...another, id: '0197a000-0000-7000-8000-00000000f001', name: 'Copia' });
  await upload(page, a);
  const b = page.getByRole('region', { name: 'Lo que haría' }).getByRole('button', { name: 'Importar' });
  await expect(b).toBeDisabled();
  await expect(b).toHaveAccessibleDescription(/Con conflictos no se puede importar/);
});

test('importar: uno más nuevo, uno que no es exportación y uno que no es JSON se dicen sin simular', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const warning = page.getByRole('region', { name: 'Importar' }).getByRole('alert');
  await upload(page, { format: 3, tonatiuh: { version: '9.0.0' } });
  await expect(warning).toContainText('más nueva que esta');
  await upload(page, { format: 1 });
  await expect(warning).toContainText('No es un archivo exportado de Tonatiuh');
  await page.getByLabel('Elegir archivo').setInputFiles({ name: 'x.json', mimeType: 'application/json', buffer: Buffer.from('{ no') });
  await expect(warning).toContainText('No es un archivo exportado de Tonatiuh');
  await expect(page.getByRole('region', { name: 'Lo que haría' })).toHaveCount(0);
});

test('exportar e importar están en Ajustes para el admin; el lector no los ve', async ({ page, home, browser }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings');
  await page.getByRole('link', { name: 'Exportar e importar' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Exportar e importar');
  page = await browser.newPage();
  await login(page, home, 'viewer');
  await go(page, home, '/settings');
  await expect(page.getByRole('link', { name: 'Exportar e importar' })).toHaveCount(0);
});

for (const language of ['es', 'en']) test(`${language}: Acerca con versión nueva e importar con simulacro caben en 360 px y pasan AA`, async ({ page, home }) => {
  await home.sim({ silence: true, available: { version: '2026.12.03-def5678abc', commit: 'def5678', contract: '1.15.0', prepared: '2026-12-03T09:00:00Z', new: true, changes: ['Se puede exportar e importar lo que escribiste'], steps: ['Respalda antes la tarjeta'] } });
  await page.setViewportSize({ width: 360, height: 800 });
  await login(page, home, 'admin', { language });
  const checks = async () => {
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished))); // so it does not measure halfway through appearing
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
    const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
    expect(r.violations.map((v) => v.id)).toEqual([]);
  };
  await go(page, home, '/settings/about');
  await page.locator('section.new').waitFor();
  await checks();
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page, language === 'es' ? 'Exportar' : 'Export')).text);
  a.data.devices[0].notes = 'otra';
  a.data.devices.push({ ...structuredClone(a.data.devices[1]), id: '0197a000-0000-7000-8000-00000000f001', name: 'Tableta nueva' });
  await upload(page, a, language === 'es' ? 'Elegir archivo' : 'Choose file');
  await page.locator('section.dryRun').waitFor();
  await checks();
});

test('1.16: con programadas, el simulacro dice cada una (acción, puerto, cuándo, su aviso) y cómo entra; las de aviso quedan por confirmar y el resultado lleva a Programadas', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  a.data.scheduledChanges = [...(a.data.scheduledChanges ?? []), { ...a.data.scheduledChanges[0], id: uid(977), action: 'poe_restart', port: 'Gi0/7', when: { type: 'weekly', hour: '04:30', days: ['saturday'] } }, { ...a.data.scheduledChanges[0], id: uid(978), port: 'Gi0/9' }];
  await upload(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await s.getByLabel(/Traer también/).check();
  const fresh = s.locator('li', { hasText: 'Gi0/7' });
  await expect(fresh).toContainText('Reiniciar PoE');
  await expect(fresh).toContainText('Cada sábado, 04:30');
  await expect(fresh).toContainText('entra activa');
  const withWarning = s.locator('li', { hasText: 'Gi0/9' }).first();
  await expect(withWarning).toContainText('Deja sin red a AP Norte');
  await expect(withWarning).toContainText('entra por confirmar');
  await s.getByRole('button', { name: 'Importar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Importar' }).click();
  const done = page.getByRole('status').filter({ hasText: 'Importado' });
  await expect(done).toContainText(/entran? desactivadas? y se confirman? con PIN en Programadas/);
  await expect(done.getByRole('link', { name: 'Ir a Programadas' })).toHaveAttribute('href', '/network/scheduled-changes');
});

test('1.16: con dos switches, cada programada del simulacro dice de cuál es', async ({ page, home }) => {
  await home.sim({ silence: true, switches: true });
  await login(page, home);
  await go(page, home, '/settings/import');
  const a = JSON.parse((await exportValue(page)).text);
  a.data.scheduledChanges = [{ ...a.data.scheduledChanges[0], id: uid(979), switch: 'sotano', action: 'poe_restart', port: 'Gi0/7', when: { type: 'weekly', hour: '04:30', days: ['saturday'] } }];
  await upload(page, a);
  const s = page.getByRole('region', { name: 'Lo que haría' });
  await s.getByLabel(/Traer también/).check();
  await expect(s.locator('li', { hasText: 'Gi0/7' })).toContainText("sotano Gi0/7");
});
