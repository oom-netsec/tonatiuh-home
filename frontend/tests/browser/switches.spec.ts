// Several switches: with only one nothing changes; with another one chosen, everything about the switch carries ?switch=.
import type { Page } from '@playwright/test';
import { login, expect, go, send, test } from './base';

/** What the page asks the API: path with its query, and the bodies of what it sends. */
const hears = (page: Page) => {
  const requests: string[] = [], bodies: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (!u.pathname.startsWith('/api/')) return;
    requests.push(decodeURIComponent(u.pathname.slice(7) + u.search));
    if (r.method() === 'POST' && r.postData()) bodies.push({ path: u.pathname.slice(7) + u.search, ...r.postDataJSON() });
  });
  return { requests, bodies };
};
const withPin = async (page: Page, button: RegExp) => {
  const d = page.getByRole('dialog');
  if (await d.getByText('Entiendo lo que se cae').count()) await d.getByLabel('Entiendo lo que se cae').check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: button }).click();
  return d;
};

test('un solo switch: las pantallas del switch quedan idénticas a las de 1.11 y nada pide ?switch=', async ({ page, home }) => {
  await home.sim({ silence: true });
  const { requests, bodies } = hears(page);
  await login(page, home);
  for (const [path, name] of [['/network/switch', 'switch'], ['/network/switch?port=Gi0/9', 'port'], ['/network/switch/template?port=Gi0%2F16&template=pc', 'template'], ['/network/scheduled-changes?port=Gi0/10', 'scheduled']] as const) {
    await go(page, home, path);
    await expect(page.locator('main [aria-busy="true"]')).toHaveCount(0);
    await expect(page.locator('main .skeleton')).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Switches' })).toHaveCount(0);
    await expect(page.locator('main'), path).toMatchAriaSnapshot({ name: `one-switch-${name}.aria.yml` });
  }
  expect(requests.some((p) => p.startsWith('/network/switches'))).toBe(true); // it does ask how many there are
  expect(requests.filter((p) => /[?&]switch=/.test(p))).toEqual([]);
  expect(bodies.filter((c) => 'switch' in c)).toEqual([]);
});

test('dos switches: se elige arriba; puertos con su nombre del switch y todo lo de un puerto lleva ?switch=', async ({ page, home }) => {
  await home.sim({ silence: true, switches: true });
  const { requests, bodies } = hears(page);
  await login(page, home);
  await go(page, home, '/network/switch');
  const nav = page.getByRole('navigation', { name: 'Switches' });
  await expect(nav.getByRole('link')).toHaveText(['Switch', 'sotano']);
  await expect(nav.getByRole('link', { name: 'Switch' })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('button', { name: 'Gi0/9', exact: true })).toBeVisible();
  await nav.getByRole('link', { name: 'sotano' }).click();
  await expect(page).toHaveURL(/\/network\/switch\?switch=sotano$/);
  await expect(nav.getByRole('link', { name: 'sotano' })).toHaveAttribute('aria-current', 'page');
  // Free names, in the switch's order; no Gi from the main one.
  await expect(page.locator('tbody td.main')).toHaveText(['Fa0/1', 'Fa0/2', 'Te1/1/1', 'Po1']);
  await expect(page.locator('tbody tr', { hasText: 'Te1/1/1' }).locator('td').nth(2)).toHaveText('sin dato'); // an SNMP switch that doesn't say its state or speed (verification 0.4 C7)
  await expect(page.getByText('sotano-sw · GS308T · Smart Managed Pro Switch')).toBeVisible(); // what an snmp switch says of itself (audit 0.4 D8)
  await expect(page.getByRole('region', { name: 'Lo que este switch no dice' }).getByRole('listitem')).toHaveText(['No publica PoE', 'No publica vecinos LLDP']); // and what it doesn't
  await expect(page.getByRole('button', { name: 'Gi0/9', exact: true })).toHaveCount(0);
  expect(requests).toContain('/network/switch?switch=sotano');
  expect(requests).toContain('/actions?switch=sotano');

  await page.getByRole('button', { name: 'Fa0/2', exact: true }).click();
  await expect.poll(() => requests.some((p) => p.startsWith('/network/switch/ports/Fa0/2?') && p.includes('switch=sotano'))).toBe(true);
  await expect.poll(() => requests).toContain('/network/switch/ports/Fa0/2/templates?switch=sotano');
  await send(page, 'Acciones rápidas', 'Apagar');
  const d = await withPin(page, /^Apagar/);
  await expect(d).toHaveCount(0);
  expect(bodies.at(-1)).toMatchObject({ path: '/actions', action: 'off', port: 'Fa0/2', switch: 'sotano' });
  await expect(page.locator('.progress')).toContainText('Fa0/2');

  // Port plans: only on the main switch for now (409 actions_only). The menu and the template say so, and nothing is simulated.
  const ONLY = 'En «sotano» por ahora no hay planes de puerto: solo en el principal';
  await page.getByRole('button', { name: 'Configs', exact: true }).click();
  const pc = page.getByRole('menuitem', { name: /Para PC/ });
  await expect(pc).toHaveAttribute('aria-disabled', 'true');
  await expect(pc).toContainText(ONLY);
  await page.keyboard.press('Escape');
  await go(page, home, '/network/switch/template?port=Fa0%2F2&template=pc&switch=sotano');
  await expect(page.getByRole('main')).toContainText(ONLY);
  await expect(page.getByRole('link', { name: 'Fa0/2' })).toHaveAttribute('href', '/network/switch?port=Fa0%2F2&switch=sotano');
  await page.waitForTimeout(500); // the dry run is requested at 350 ms: it must not appear
  expect(requests.filter((p) => p.includes('/dryRun'))).toEqual([]);

  // Schedule: it comes with the switch and its ports, simulates and sends with it.
  await go(page, home, '/network/switch?port=Fa0/1&switch=sotano');
  await send(page, 'Configs', 'Programar…');
  await expect(page).toHaveURL(/\/network\/scheduled-changes\?port=Fa0%2F1&switch=sotano$/);
  const f = page.getByRole('form', { name: 'Programar' });
  await expect(f.getByLabel('Puerto')).toHaveValue('Fa0/1');
  await expect(f.getByLabel('Puerto').locator('option')).toHaveText(['—', /^Fa0\/1/, /^Fa0\/2/, /^Te1\/1\/1/, /^Po1/]);
  await f.getByLabel('Qué hace').selectOption('bounce');
  await f.getByLabel('Cada semana').check();
  await f.getByLabel('sábado').check();
  await f.getByLabel('Hora').fill('04:30');
  await expect(f.getByRole('status')).toContainText(/Le toca:/);
  expect(requests.filter((p) => p.startsWith('/scheduledChanges/simulate')).every((p) => p.includes('switch=sotano'))).toBe(true);
  await f.getByRole('button', { name: 'Programar' }).click();
  await withPin(page, /^Programar/);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(bodies.at(-1)).toMatchObject({ path: '/scheduledChanges', action: 'bounce', port: 'Fa0/1', switch: 'sotano' });
  await expect(page.locator('li', { hasText: /Reiniciar enlace en sotano Fa0\/1/ })).toBeVisible();
});

test('dos switches: el tráfico de otro no se pinta en este, y una clave que no existe lo dice', async ({ page, home }) => {
  await home.sim({ silence: true, switches: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  const cell = (port: string) => page.locator('tbody tr', { hasText: port }).locator('td').nth(4);
  const before = await cell('Gi0/9').textContent();
  const t = (sw: string | undefined, port: string, inBps: number) => home.sim({ event: 'traffic', data: { when: new Date().toISOString(), ...(sw ? { switch: sw } : {}), ports: [{ port, inBps, outBps: 1 }] } });
  await t('sotano', 'Gi0/9', 987e6);
  await t(undefined, 'Gi0/8', 7e6); // arrives later: if this one was already painted, the other already went through
  await expect(cell('Gi0/8')).toHaveText('7.0 Mb/s');
  await expect(cell('Gi0/9')).toHaveText(before!);
  await page.getByRole('navigation', { name: 'Switches' }).getByRole('link', { name: 'sotano' }).click();
  await t('sotano', 'Fa0/1', 5e6);
  await expect(cell('Fa0/1')).toHaveText('5.0 Mb/s');
  await go(page, home, '/network/switch?switch=nada');
  await expect(page.getByRole('main')).toContainText('No hay un switch «nada»');
});

test('switch que solo se lee: se dice arriba, no se guarda ni se manda nada; su respaldo sale con su nombre', async ({ page, home }) => {
  await home.sim({ silence: true, switches: true, readsBasement: true });
  await login(page, home);
  await go(page, home, '/network/switch?switch=sotano');
  const READS = 'Este switch solo se lee: el ejecutor no lo tiene configurado para escribir';
  await expect(page.getByRole('main')).toContainText(READS);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await page.getByRole('button', { name: 'Fa0/1', exact: true }).click();
  await page.getByRole('button', { name: 'Acciones rápidas', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toContainText(READS);
  await page.keyboard.press('Escape');
  // The main switch works as always.
  await go(page, home, '/network/switch');
  await expect(page.getByRole('main')).not.toContainText(READS);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeEnabled();
  // Backups: the other switch with its name; comparing ports only on the main one (its ports are different).
  await go(page, home, '/operations/backups');
  const other = page.locator('section').filter({ has: page.getByRole('heading', { name: 'Switch sotano' }) }).last();
  await expect(other).toBeVisible();
  await expect(other.getByRole('button', { name: 'Comparar puertos' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Comparar puertos' })).toHaveCount(1);
});

test('switch sin tabla CDP: no se sabe cuál es el enlace y no se le escribe; se dice arriba', async ({ page, home }) => {
  await home.sim({ silence: true, switches: true, noCdpBasement: true });
  await login(page, home);
  await go(page, home, '/network/switch?switch=sotano');
  const CDP = 'No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch';
  await expect(page.getByRole('main')).toContainText(CDP);
  await expect(page.getByRole('button', { name: 'Guardar en el switch' })).toBeDisabled();
  await page.getByRole('button', { name: 'Fa0/1', exact: true }).click();
  await page.getByRole('button', { name: 'Acciones rápidas', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: /^Apagar/ })).toContainText(CDP);
});
