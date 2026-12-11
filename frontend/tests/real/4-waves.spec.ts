// Waves 3, 4a and 5 with the real services.
import { expect, go, test } from './base';

test('paneles: se crea, se acomoda, se guarda y vuelve igual; otra pantalla lo ve cambiar; cada quien los suyos; el de la pared', async ({ page, home, browser, spy }) => {
  test.setTimeout(120_000);
  await home.session(page.context(), 'viewer');
  await go(page, home, '/panels');
  const d = page.getByRole('dialog'), piece = (p: typeof page, n: string) => p.getByRole('region', { name: n, exact: true });
  await page.getByRole('button', { name: 'Panel nuevo' }).click();
  await d.getByLabel('Nombre').fill('Noche');
  await d.getByRole('button', { name: 'Crear' }).click();
  for (const n of ['Internet', 'Por atender', 'Impresión 3D']) {
    await page.getByRole('button', { name: 'Agregar' }).click();
    await d.getByRole('button', { name: n }).click();
    await expect(piece(page, n)).toBeVisible();
  }
  await page.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByRole('button', { name: 'Acomodar' })).toBeVisible();
  await page.reload();
  for (const n of ['Internet', 'Por atender', 'Impresión 3D']) await expect(piece(page, n)).toBeVisible();
  const { panels } = await home.request('viewer', 'GET', '/panels'), own = panels[0];
  expect((await home.request('admin', 'GET', '/panels')).panels).toEqual([]);
  // Saved from another screen: it arrives on its own.
  await home.request('viewer', 'PUT', `/panels/${own.id}`, { revision: own.revision, name: 'Noche', pieces: own.pieces.slice(0, 1), scene: null });
  await expect(piece(page, 'Por atender')).toHaveCount(0, { timeout: 10_000 });
  await expect(piece(page, 'Internet')).toBeVisible();
  expect(spy.complaints).toEqual([]);
  // The wall: only the one an admin sets, and if it is removed, the usual one.
  const mine = await home.request('admin', 'POST', '/panels', { name: 'Pasillo', pieces: [{ id: 'a', type: 'presence', width: 2, height: 1, title: 'Quién está' }], scene: null });
  const key = (await home.request('viewer', 'GET', '/settings/walls').catch(() => home.request('admin', 'GET', '/settings/walls')))[0];
  const c = await browser.newContext();
  await home.session(c, 'wall');
  const wall = await c.newPage();
  await go(wall, home, '/wall');
  await expect(wall.locator('.hour')).toBeVisible();
  const a = await (await browser.newContext()).newPage();
  await home.session(a.context(), 'admin');
  await go(a, home, '/settings/wall');
  await a.getByLabel(`Panel de ${key.name}`).selectOption({ label: 'Pasillo' });
  await expect(piece(wall, 'Quién está')).toBeVisible({ timeout: 15_000 });
  await home.request('admin', 'DELETE', `/panels/${mine.id}`);
  await expect(piece(wall, 'Quién está')).toHaveCount(0, { timeout: 15_000 });
  await expect(wall.locator('.hour')).toBeVisible();
  await a.context().close();
  await c.close();
});

test('programados: se programa con PIN, corre a su hora una vez y se ve; lo protegido ni se ofrece; se cancela sin PIN', async ({ page, home }) => {
  test.setTimeout(360_000);
  await home.session(page.context(), 'admin');
  const en = (ms: number) => { const p = Object.fromEntries(new Intl.DateTimeFormat('en-CA', { timeZone: 'UTC', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).formatToParts(Date.now() + ms).map((x) => [x.type, x.value])); return { date: `${p.year}-${p.month}-${p.day}`, hour: `${p.hour}:${p.minute}` }; };
  const l = (await home.request('admin', 'GET', '/actions')) as any[], port = 'Gi0/9';
  console.log('  programables:', JSON.stringify(l.filter((x) => x.port).map((x) => [x.port, x.schedulable.length, x.warning ? 'warning' : ''])));
  for (const x of l.filter((y) => y.port)) expect(x.notSchedulable === null, x.port).toBe(x.schedulable.length > 0);
  expect(l.find((x) => x.port === port).schedulable).toContain('bounce');
  await go(page, home, `/network/scheduled-changes?port=${encodeURIComponent(port)}`);
  const f = page.getByRole('form', { name: 'Programar' }), d = page.getByRole('dialog');
  // What is untouchable is not offered, with its reason.
  await f.getByLabel('Puerto').selectOption('Gi0/7');
  await expect(f.getByLabel('Qué hace')).toBeDisabled();
  await expect(f).toContainText('protegido');
  const send = async () => {
    await f.getByRole('button', { name: 'Programar' }).click();
    await d.getByLabel('PIN').fill(home.pin);
    await d.getByRole('button', { name: 'Programar' }).click();
    const understood = d.getByLabel('Entiendo lo que se cae');
    await Promise.race([expect(d).toHaveCount(0), understood.waitFor()]);
    if (await understood.count()) { await understood.check(); await d.getByLabel('PIN').fill(home.pin); await d.getByRole('button', { name: 'Programar' }).click(); }
    await expect(d).toHaveCount(0);
  };
  await f.getByLabel('Puerto').selectOption(port);
  await f.getByLabel('Qué hace').selectOption('bounce');
  const { date, hour } = en(125_000);
  await f.getByLabel('Una vez').check();
  await f.getByLabel('Día', { exact: true }).fill(date);
  await f.getByLabel('Hora').fill(hour);
  await expect(f.getByRole('status').first()).toContainText(`Le toca:`);
  await send();
  const li = page.locator('li', { hasText: `Reiniciar enlace en ${port}` });
  await expect(li).toContainText('la programó');
  await expect.poll(async () => (await li.innerText()).replace(/\s+/g, ' '), { timeout: 240_000, intervals: [1000] }).toMatch(/Se hizo/);
  console.log('  corrida:', (await li.innerText()).replace(/\s+/g, ' '));
  const s = (await home.request('admin', 'GET', '/scheduledChanges')).data.find((x: any) => x.port === port);
  expect([s.active, s.last.result]).toEqual([false, 'done']);
  // Weekly, and it is cancelled without a PIN.
  const poe = l.find((x) => x.schedulable.includes('poe_restart')).port as string;
  await go(page, home, `/network/scheduled-changes?port=${encodeURIComponent(poe)}`);
  await f.getByLabel('Qué hace').selectOption('poe_restart');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status').first()).toContainText(/sábado/);
  await send();
  const week = page.locator('li', { hasText: `Reiniciar PoE en ${poe}` });
  await week.getByRole('button', { name: /^Cancelar/ }).click();
  await expect(d.getByLabel('PIN')).toHaveCount(0);
  await d.getByRole('button', { name: 'Cancelar' }).last().click();
  await expect(week).toContainText('cancelada por');
});

test('reporte y tendencias: una casa recién instalada lo dice, sin inventar', async ({ page, home, spy }) => {
  await home.session(page.context(), 'viewer');
  // The month appears with its first complete hour: there is none here, and with data it is only tested in the simulator.
  const months = await home.request('viewer', 'GET', '/operations/reports');
  await go(page, home, '/operations/report');
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.getByText(months.length ? /Mes incompleto/ : 'Todavía no hay un mes con datos.')).toBeVisible();
  const t = await home.request('viewer', 'GET', '/operations/trends');
  console.log('  meses:', months.length, 'tendencias:', t.data.length, 'sin historia:', t.noHistory.length, JSON.stringify(t.noHistory[0]));
  expect(t.data).toEqual([]);
  await go(page, home, '/operations/trends');
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  // The core speaks English; the screen says it again in Spanish from the text key.
  const d = t.noHistory[0]?.texts?.reason?.data;
  if (d) await expect(page.locator('main')).toContainText(`Hay ${d.n} ${d.n === 1 ? 'día' : 'días'} con datos; faltan ${d.missing}`);
  await expect(page.locator('main')).not.toContainText(/NaN|undefined|va a fallar/i);
  expect(spy.complaints).toEqual([]);
});

test('bloquear en el Wi-Fi, sin configurar: lo dice, no ofrece nada y no abre nada; la ficha dice que no se lee', async ({ page, home }) => {
  await home.session(page.context(), 'admin');
  await go(page, home, '/network/wifi');
  const b = page.getByRole('region', { name: 'Bloqueados' });
  await expect(b).toContainText('no está configurado en el ejecutor');
  await expect(b).toContainText('la lista de intocables');
  await expect(page.getByRole('button', { name: /^(Bloquear|Desbloquear)/ })).toHaveCount(0);
  // one that is not read on its own (the switch is: its detail says «Todavía no se ha podido leer» or its version)
  const eq = (await home.request('admin', 'GET', '/devices')).data.find((e: any) => !['switch', 'controller', 'ap', 'server', 'printer'].includes(e.type));
  await go(page, home, `/devices/${eq.id}`);
  await expect(page.getByRole('heading', { name: 'Ficha', exact: true })).toBeVisible();
  await expect(page.locator('main')).toContainText('se escribe a mano');
});
