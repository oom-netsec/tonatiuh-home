// Olas 3, 4a y 5 (contrato 1.8) con los servicios de verdad.
import { expect, ir, test } from './base';

test('paneles: se crea, se acomoda, se guarda y vuelve igual; otra pantalla lo ve cambiar; cada quien los suyos; el de la pared', async ({ page, casa, browser, espia }) => {
  test.setTimeout(120_000);
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/paneles');
  const d = page.getByRole('dialog'), pieza = (p: typeof page, n: string) => p.getByRole('region', { name: n, exact: true });
  await page.getByRole('button', { name: 'Panel nuevo' }).click();
  await d.getByLabel('Nombre').fill('Noche');
  await d.getByRole('button', { name: 'Crear' }).click();
  for (const n of ['Internet', 'Por atender', 'Impresión 3D']) {
    await page.getByRole('button', { name: 'Agregar' }).click();
    await d.getByRole('button', { name: n }).click();
    await expect(pieza(page, n)).toBeVisible();
  }
  await page.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  await page.reload();
  for (const n of ['Internet', 'Por atender', 'Impresión 3D']) await expect(pieza(page, n)).toBeVisible();
  const { paneles } = await casa.pedir('lector', 'GET', '/paneles'), suyo = paneles[0];
  expect((await casa.pedir('admin', 'GET', '/paneles')).paneles).toEqual([]);
  // Guardado desde otra pantalla: llega solo.
  await casa.pedir('lector', 'PUT', `/paneles/${suyo.id}`, { revision: suyo.revision, nombre: 'Noche', piezas: suyo.piezas.slice(0, 1), escena: null });
  await expect(pieza(page, 'Por atender')).toHaveCount(0, { timeout: 10_000 });
  await expect(pieza(page, 'Internet')).toBeVisible();
  expect(espia.quejas).toEqual([]);
  // La pared: solo el que le pone un admin, y si se le quita, la de siempre.
  const mio = await casa.pedir('admin', 'POST', '/paneles', { nombre: 'Pasillo', piezas: [{ id: 'a', tipo: 'presencia', ancho: 2, alto: 1, titulo: 'Quién está' }], escena: null });
  const llave = (await casa.pedir('lector', 'GET', '/ajustes/paredes').catch(() => casa.pedir('admin', 'GET', '/ajustes/paredes')))[0];
  const c = await browser.newContext();
  await casa.sesion(c, 'pared');
  const pared = await c.newPage();
  await ir(pared, casa, '/pared');
  await expect(pared.locator('.hora')).toBeVisible();
  const a = await (await browser.newContext()).newPage();
  await casa.sesion(a.context(), 'admin');
  await ir(a, casa, '/ajustes/pared');
  await a.getByLabel(`Panel de ${llave.nombre}`).selectOption({ label: 'Pasillo' });
  await expect(pieza(pared, 'Quién está')).toBeVisible({ timeout: 15_000 });
  await casa.pedir('admin', 'DELETE', `/paneles/${mio.id}`);
  await expect(pieza(pared, 'Quién está')).toHaveCount(0, { timeout: 15_000 });
  await expect(pared.locator('.hora')).toBeVisible();
  await a.context().close();
  await c.close();
});

test('programados: se programa con PIN, corre a su hora una vez y se ve; lo protegido ni se ofrece; se cancela sin PIN', async ({ page, casa }) => {
  test.setTimeout(360_000);
  await casa.sesion(page.context(), 'admin');
  const en = (ms: number) => { const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: 'UTC', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(Date.now() + ms).map((x) => [x.type, x.value])); return { fecha: `${p.year}-${p.month}-${p.day}`, hora: `${p.hour}:${p.minute}` }; };
  const l = (await casa.pedir('admin', 'GET', '/acciones')) as any[], puerto = 'Gi0/9';
  console.log('  programables:', JSON.stringify(l.filter((x) => x.puerto).map((x) => [x.puerto, x.programables.length, x.aviso ? 'aviso' : ''])));
  for (const x of l.filter((y) => y.puerto)) expect(x.noProgramable === null, x.puerto).toBe(x.programables.length > 0);
  expect(l.find((x) => x.puerto === puerto).programables).toContain('bounce');
  await ir(page, casa, `/red/programados?puerto=${encodeURIComponent(puerto)}`);
  const f = page.getByRole('form', { name: 'Programar' }), d = page.getByRole('dialog');
  // Lo intocable no se ofrece, con su motivo.
  await f.getByLabel('Puerto').selectOption('Gi0/3');
  await expect(f.getByLabel('Qué hace')).toBeDisabled();
  await expect(f).toContainText('protegido');
  const mandar = async () => {
    await f.getByRole('button', { name: 'Programar' }).click();
    await d.getByLabel('PIN').fill(casa.pin);
    await d.getByRole('button', { name: 'Programar' }).click();
    const entiendo = d.getByLabel('Entiendo lo que se cae');
    await Promise.race([expect(d).toHaveCount(0), entiendo.waitFor()]);
    if (await entiendo.count()) { await entiendo.check(); await d.getByLabel('PIN').fill(casa.pin); await d.getByRole('button', { name: 'Programar' }).click(); }
    await expect(d).toHaveCount(0);
  };
  await f.getByLabel('Puerto').selectOption(puerto);
  await f.getByLabel('Qué hace').selectOption('bounce');
  const { fecha, hora } = en(125_000);
  await f.getByLabel('Una vez').check();
  await f.getByLabel('Día', { exact: true }).fill(fecha);
  await f.getByLabel('Hora').fill(hora);
  await expect(f.getByRole('status').first()).toContainText(`Le toca:`);
  await mandar();
  const li = page.locator('li', { hasText: `Reiniciar enlace en ${puerto}` });
  await expect(li).toContainText('la programó');
  await expect.poll(async () => (await li.innerText()).replace(/\s+/g, ' '), { timeout: 240_000, intervals: [1000] }).toMatch(/Se hizo/);
  console.log('  corrida:', (await li.innerText()).replace(/\s+/g, ' '));
  const s = (await casa.pedir('admin', 'GET', '/programadas')).datos.find((x: any) => x.puerto === puerto);
  expect([s.activa, s.ultima.resultado]).toEqual([false, 'hecha']);
  // Semanal, y se cancela sin PIN.
  const poe = l.find((x) => x.programables.includes('poe_reiniciar')).puerto as string;
  await ir(page, casa, `/red/programados?puerto=${encodeURIComponent(poe)}`);
  await f.getByLabel('Qué hace').selectOption('poe_reiniciar');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status').first()).toContainText(/sábado/);
  await mandar();
  const sem = page.locator('li', { hasText: `Reiniciar PoE en ${poe}` });
  await sem.getByRole('button', { name: /^Cancelar/ }).click();
  await expect(d.getByLabel('PIN')).toHaveCount(0);
  await d.getByRole('button', { name: 'Cancelar' }).last().click();
  await expect(sem).toContainText('cancelada por');
});

test('reporte y tendencias: una casa recién instalada lo dice, sin inventar', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'lector');
  // El mes aparece con su primera hora completa: aquí no la hay, y con datos solo se prueba en el simulador.
  const meses = await casa.pedir('lector', 'GET', '/operacion/reportes');
  await ir(page, casa, '/operacion/reporte');
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.getByText(meses.length ? /Mes incompleto/ : 'Todavía no hay un mes con datos.')).toBeVisible();
  const t = await casa.pedir('lector', 'GET', '/operacion/tendencias');
  console.log('  meses:', meses.length, 'tendencias:', t.datos.length, 'sin historia:', t.sinHistoria.length, JSON.stringify(t.sinHistoria[0]));
  expect(t.datos).toEqual([]);
  await ir(page, casa, '/operacion/tendencias');
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  if (t.sinHistoria[0]) await expect(page.locator('main')).toContainText(t.sinHistoria[0].motivo ?? '');
  await expect(page.locator('main')).not.toContainText(/NaN|undefined|va a fallar/i);
  expect(espia.quejas).toEqual([]);
});

test('bloquear en el Wi-Fi, sin configurar: lo dice, no ofrece nada y no abre nada; la ficha dice que no se lee', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/red/wifi');
  const b = page.getByRole('region', { name: 'Bloqueados' });
  await expect(b).toContainText('no está configurado en el ejecutor');
  await expect(b).toContainText('la lista de intocables');
  await expect(page.getByRole('button', { name: /^(Bloquear|Desbloquear)/ })).toHaveCount(0);
  // uno que no se lee solo (el switch sí se lee: su ficha dice «Todavía no se ha podido leer» o su versión)
  const eq = (await casa.pedir('admin', 'GET', '/equipos')).datos.find((e: any) => !['switch', 'controlador', 'ap', 'servidor', 'impresora'].includes(e.tipo));
  await ir(page, casa, `/equipos/${eq.id}`);
  await expect(page.getByRole('heading', { name: 'Ficha', exact: true })).toBeVisible();
  await expect(page.locator('main')).toContainText('se escribe a mano');
});
