// The six sections, the wall and the login, with each account, against the real services.
import { expect, spy, until, go, test, type Role, EXPECTED } from './base';

// What must never be read on screen: null fields, JSON, internal keys, identifiers, broken dates.
const RAW = /undefined|\bnull\b|\bNaN\b|Invalid Date|\[object|\{"|\[\]|\ben_uso\b|\bin_progress\b|rolRed|ipEsperada|seApagaAProposito|[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-|\b(?:net|ap|sw|pc|pi)\.[A-Za-z]|\bDvr\b|— %|-100 dBm|−100|(?<![\d.,])0 Mb\/s|SNR 0|\b1 equipos|5 GHz, 0\b/;
// Responses that are part of the deal with the backend (docs/estado/frontend.md).
const EXPECTED_ERRORS = [/^503 GET \/api\/v1\/cameras\/[0-9a-f-]+\/stream/,
  /^404 GET \/api\/v1\/operations\/metrics\/wifi/, ...EXPECTED]; // whoever was never on the Wi-Fi; cameras still without a password; and what is foreseen (base.ts)

async function routes(home: any) {
  const eq = (await home.request('admin', 'GET', '/devices')).data as { id: string }[];
  return ['/', '/network', '/network/switch', '/network/switch/template?port=Gi0%2F9&template=pc', '/operations/audit', '/network/wifi', '/network/distance', '/network/neighbors', '/network/addresses', '/devices', '/devices/pending', '/devices/on-your-network', '/devices/presence', '/network/record/00:00:5e:00:53:aa', '/network/record/00:00:5e:00:53:ab', '/network/record/00:00:5e:00:53:53', '/devices/connectors', '/devices/guides', '/devices/new', ...eq.map((e) => `/devices/${e.id}`), '/cameras', '/operations', '/operations/incidents', '/operations/timeline', '/operations/backups', '/operations/changes', '/operations/audit-log', '/operations/provider', '/operations/power', '/operations/metrics', '/panels', '/network/scheduled-changes', '/operations/report', '/operations/trends', '/settings', '/settings/users', '/settings/sessions', '/settings/wall', '/settings/sources', '/settings/about'];
}

test('entrada: contraseña mala, buena, salir y secciones con el teclado', async ({ page, home, spy }) => {
  await page.goto(home.base);
  await page.getByLabel('Usuario').fill('admin');
  await page.getByLabel('Contraseña').fill('no es esta');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('alert')).not.toBeEmpty();
  console.log('  contraseña mala:', await page.getByRole('alert').innerText());
  await page.getByLabel('Contraseña').fill(home.keys.admin);
  await page.keyboard.press('Enter');
  for (const s of ['Red', 'Equipos', 'Cámaras', 'Operación', 'Ajustes', 'Casa']) {
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: s }).click();
    await expect(page.locator('h1').first()).toBeVisible();
  }
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('button', { name: 'Salir' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(spy.complaints).toEqual([]);
  expect(spy.responses.map((x) => `${x.state} ${x.method} ${x.path}`).filter((x) => !/^401 .*\/session$/.test(x) && !/^503 GET .*\/first-run$/.test(x))).toEqual([]); // no gateway in the rehearsal means no CA: no_data.ca
});

for (const role of ['admin', 'viewer', 'wall'] as Role[])
  test(`${role}: todas las vistas sin errores, sin 4xx ni 5xx inesperados y sin texto crudo`, async ({ browser, home }) => {
    test.setTimeout(180_000);
    const c = await browser.newContext({ viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' });
    await home.session(c, role, role === 'viewer' ? { theme: 'ivory', level: 'plus' } : {});
    const p = await c.newPage(), e = spy(p), badStreams: string[] = [];
    for (const r of role === 'wall' ? ['/wall'] : await routes(home)) {
      e.complaints.length = e.responses.length = 0;
      await go(p, home, r);
      await expect(p.locator('[aria-busy=true]')).toHaveCount(0);
      await p.waitForTimeout(350);
      const t = await p.locator('body').innerText(), x = RAW.exec(t);
      if (x) badStreams.push(`${r}: texto crudo «${t.slice(Math.max(0, x.index - 25), x.index + 45).replaceAll('\n', ' ')}»`);
      badStreams.push(...e.complaints.map((q) => `${r}: ${q}`), ...e.responses.filter((y) => !EXPECTED_ERRORS.some((z) => z.test(`${y.state} ${y.method} ${y.path}`))).map((y) => `${r}: ${y.state} ${y.method} ${y.path} ${y.body.trim()}`));
    }
    await c.close();
    expect(badStreams).toEqual([]);
  });

test('un equipo que nunca se ha visto lo dice en calma, sin «Reintentar»', async ({ page, home }) => {
  await home.session(page.context(), 'viewer');
  const sw = (await home.request('viewer', 'GET', '/devices')).data.find((e: any) => e.type === 'switch');
  await go(page, home, `/devices/${sw.id}`);
  await expect(page.getByText('Sin historial todavía.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
});

test('las fuentes y las métricas salen con nombre', async ({ page, home }) => {
  await until('el consumo, que necesita dos lecturas', async () => (await home.request('viewer', 'GET', '/settings/sources')).some((f: any) => f.id === 'usage'), 90_000);
  await home.session(page.context(), 'viewer');
  await go(page, home, '/settings/sources');
  for (const n of ['Cámaras', 'Computadora', 'Consumo del módem', 'Controlador Wi-Fi', 'Vigilancia', 'Redes vecinas']) await expect(page.locator('td.main', { hasText: n })).toHaveCount(1);
  await until('la métrica de la computadora', async () => (await home.request('viewer', 'GET', '/operations/metrics')).some((k: string) => /^pc\..*cpu$/.test(k)));
  await go(page, home, '/operations/metrics');
  const or = await page.getByLabel('Medición').locator('option').allInnerTexts();
  expect(or).toContain('Procesador de Computadora de ejemplo');
  expect(or).toContain('Entra por Gi0/1');
  expect(or.filter((x) => /\.[a-z]/.test(x))).toEqual([]);
  const cpu = page.waitForResponse((x) => /metrics\/pc\./.test(x.url()));
  await go(page, home, '/devices/connectors');
  expect((await cpu).status()).toBe(200);
});

test('cámaras: el estado es el de cada cámara y, sin video, lo dice', async ({ page, home, spy }) => {
  await home.session(page.context(), 'admin');
  const eq = (await home.request('admin', 'GET', '/devices')).data;
  for (const n of ['Cámara ejemplo', 'DVR ejemplo']) await home.request('admin', 'PUT', `/devices/${eq.find((e: any) => e.name === n).id}/secret`, { user: 'camera', password: '123-rehearsal' }, true).catch((x) => console.log('  secreto:', String(x)));
  await until('las cámaras en línea', async () => (await home.request('viewer', 'GET', '/cameras')).some((c: any) => c.state === 'ok'), 90_000);
  await go(page, home, '/cameras');
  const l = await home.request('viewer', 'GET', '/cameras');
  const T: Record<string, string> = { ok: 'En línea', warning: 'Con aviso', down: 'Caído', unknown: 'Sin dato' };
  for (const c of l) await expect(page.locator('.camera', { hasText: c.name }).locator('.state').first()).toContainText(T[c.state]!);
  const r = page.waitForResponse((x) => x.url().includes('/stream'));
  await page.getByRole('button', { name: `Ver ${l[0].name} en grande` }).click();
  const f = await r;
  expect(f.status()).toBe(200);
  console.log('  flujo:', JSON.stringify({ ...(await f.json()) }).replace(/key=[^"&]+/g, 'clave=…'));
  await expect(page.locator('dialog .says')).toBeVisible({ timeout: 15_000 });
  expect(spy.complaints).toEqual([]);
});

for (const [width, height] of [[1366, 1024], [1920, 1080], [1180, 820]] as const)
  test(`nada tapa ni encima el texto de Casa ni de la pared a ${width}×${height}`, async ({ page, home }) => {
    await page.setViewportSize({ width: width, height: height });
    await home.session(page.context(), 'viewer');
    const covered = (sel: string) => page.evaluate((s) => {
      const boxes = [...document.querySelectorAll(s)].flatMap((e) => { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), r: { t: string; b: DOMRect }[] = []; for (let n = w.nextNode(); n; n = w.nextNode()) { if (!n.textContent!.trim() || n.parentElement!.closest('.viewer-only, [aria-hidden=true]')) continue; const g = document.createRange(); g.selectNodeContents(n); r.push({ t: n.textContent!.trim(), b: g.getBoundingClientRect() }); } return r; });
      const bad: string[] = [];
      const rot = [...document.querySelectorAll('.scene .floor')].filter((x) => getComputedStyle(x).visibility !== 'hidden').map((x) => ({ t: x.textContent!.trim(), b: x.getBoundingClientRect() }));
      for (const c of boxes) for (const or of rot) if (c.b.left < or.b.right - 1 && or.b.left < c.b.right - 1 && c.b.top < or.b.bottom - 1 && or.b.top < c.b.bottom - 1) bad.push(`${c.t} × ${or.t}`);
      return bad;
    }, sel);
    await go(page, home, '/');
    await page.waitForTimeout(800);
    expect(await covered('.side, .said')).toEqual([]);
    const c2 = await page.context().browser()!.newContext({ viewport: { width: width, height: height } });
    await home.session(c2, 'wall');
    const p = await c2.newPage();
    await go(p, home, '/wall');
    await p.waitForTimeout(800);
    // the house paints over whatever is underneath: each row on the right must be the topmost thing
    const down = await p.evaluate(() => {
      document.querySelector('.scene')!.setAttribute('data-test', '');
      const sheet = new CSSStyleSheet(); sheet.replaceSync('.scene[data-test], .scene[data-test] * { pointer-events: auto !important; }'); document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
      return [...document.querySelectorAll('.side li, .side h2, .left h1, .left dd, .left .hour')].filter((e) => { const b = e.getBoundingClientRect(); return [4, b.width / 2, b.width - 4].some((x) => document.elementFromPoint(b.left + x, b.top + b.height / 2)?.closest('.scene')); }).map((e) => (e as HTMLElement).innerText.slice(0, 30));
    });
    await c2.close();
    expect(down).toEqual([]);
  });
