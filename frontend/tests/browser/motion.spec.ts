// The choreography: pieces arriving in cascade, strokes, figures, indicator and curtain. And its limits: readable soon, still afterwards.
import type { Page } from '@playwright/test';
import { login, expect, go, test, uid } from './base';

const section = (page: Page, n: string) => page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: n });
// Records each animation that starts: who, when it ends and what it moves.
const records = () => {
  const w = window as any, a = Element.prototype.animate;
  w.__anim = [];
  Element.prototype.animate = function (this: Element, k: any, or: any) {
    const x = a.call(this, k, or), t = x.effect!.getComputedTiming();
    w.__anim.push({ t: performance.now(), el: this.className?.toString() || this.tagName, tag: this.tagName, delay: Number(t.delay), end: Number(t.endTime), props: [...new Set((x.effect as KeyframeEffect).getKeyframes().flatMap((f) => Object.keys(f)))], opaque: JSON.stringify(k).includes('"opacity":0') });
    return x;
  };
};
const views = (page: Page) => page.evaluate(() => (window as any).__anim as { t: number; el: string; tag: string; delay: number; end: number; props: string[]; opaque: boolean }[]);
const clean = (page: Page) => page.evaluate(() => { (window as any).__anim.length = 0; });

for (const [width, height] of [[390, 844], [834, 1194], [1194, 834], [1920, 1080]] as const)
  test(`cascada al cambiar de sección a ${width}×${height}: escalonada, completa antes de 700 ms y sin nada vivo después`, async ({ page, home }) => {
    await page.setViewportSize({ width: width, height: height });
    await page.addInitScript(records);
    await home.sim({ silence: true });
    await login(page, home);
    await go(page, home, '/');
    await page.waitForTimeout(1500);
    for (const s of ['Equipos', 'Operación', 'Ajustes']) {
      await clean(page);
      await section(page, s).click();
      await page.waitForTimeout(1500);
      const l = (await views(page)).filter((x) => x.opaque && x.tag !== 'I');
      expect(l.length, s).toBeGreaterThan(2);
      expect(new Set(l.map((x) => x.delay)).size, s).toBeGreaterThan(2);
      expect(l.length, s).toBeLessThanOrEqual(30); // Base: few layers
      expect(Math.max(...l.map((x) => x.end)), s).toBeLessThanOrEqual(700);
    }
    await page.waitForTimeout(800);
    expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
  });

test('volver a una página ya vista es más corto', async ({ page, home }) => {
  await page.addInitScript(records);
  await login(page, home);
  await go(page, home, '/');
  const lasts = async (s: string) => { await clean(page); await section(page, s).click(); await page.waitForTimeout(1300); return Math.max(...(await views(page)).filter((x) => x.opaque).map((x) => x.end)); };
  const first = await lasts('Equipos');
  await lasts('Ajustes');
  expect(await lasts('Equipos')).toBeLessThan(first * 0.7);
});

test('un dato vivo no reanima la página: solo rueda su cifra', async ({ page, home }) => {
  await page.addInitScript(records);
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(3000);
  await clean(page);
  await home.sim({ event: 'state', data: { device: uid(12), state: 'down', since: new Date().toISOString() } });
  await home.sim({ event: 'source', data: { id: 'host', state: 'warning', lastGood: null, error: 'x', intervalS: 60 } });
  await page.waitForTimeout(1500);
  expect(await views(page)).toEqual([]);
});

test('un estado que cambia lo acusa una vez', async ({ page, home }) => {
  await page.addInitScript(records);
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/devices');
  await page.waitForTimeout(2500);
  await clean(page);
  await home.sim({ event: 'state', data: { device: uid(12), state: 'down', since: new Date().toISOString() } });
  await expect.poll(async () => (await views(page)).length).toBe(1);
  expect((await views(page))[0]).toMatchObject({ tag: 'svg' });
});

test('se puede tocar desde el primer momento, en Base y en Plus', async ({ page, home }) => {
  for (const level of ['base', 'plus']) {
    await login(page, home, 'admin', { level });
    await go(page, home, '/');
    await page.evaluate(() => { const l = [...document.querySelectorAll('nav[aria-label=Secciones] a')].find((a) => a.textContent!.includes('Equipos')) as HTMLElement; l.click(); });
    // with the real mouse and without Playwright's wait, which waits for everything to settle
    const b = await (await page.waitForFunction(() => { const x = [...document.querySelectorAll('button')].find((y) => y.textContent!.trim() === 'Retirados')?.getBoundingClientRect(); return x?.width ? { x: x.left + x.width / 2, y: x.top + x.height / 2, live: document.getAnimations().length } : null; }, null, { polling: 5 })).jsonValue();
    expect(b!.live, level).toBeGreaterThan(3); // mid-choreography
    await page.mouse.click(b!.x, b!.y);
    await expect(page.getByRole('button', { name: 'Retirados' })).toHaveAttribute('aria-pressed', 'true');
  }
});

test('en Plus un toque a la página nueva mientras la vieja se va llega a su sitio, aunque el equipo sea lento', async ({ page, home }) => {
  await login(page, home, 'admin', { level: 'plus' });
  await go(page, home, '/');
  await page.waitForTimeout(1500);
  // A slow device: a view transition, if the exit still used one, would take a second to capture the new page; Chromium sends clicks meanwhile to <html>.
  await page.evaluate(() => { const f = document.startViewTransition?.bind(document); if (f) document.startViewTransition = ((c: () => Promise<void>) => f(async () => { await c(); await new Promise((r) => setTimeout(r, 1000)); })) as typeof document.startViewTransition; });
  await page.evaluate(() => { (window as any).__to = []; addEventListener('pointerdown', (e) => (window as any).__to.push((e.target as Element).tagName), true); });
  await page.evaluate(() => { const l = [...document.querySelectorAll('nav[aria-label=Secciones] a')].find((a) => a.textContent!.includes('Equipos')) as HTMLElement; l.click(); });
  // the real mouse, as soon as the button has a place
  const b = await (await page.waitForFunction(() => { const x = [...document.querySelectorAll('button')].find((y) => y.textContent!.trim() === 'Retirados')?.getBoundingClientRect(); return x?.width ? { x: x.left + x.width / 2, y: x.top + x.height / 2 } : null; }, null, { polling: 5 })).jsonValue();
  await page.mouse.click(b!.x, b!.y);
  expect(await page.evaluate(() => (window as any).__to)).toEqual(['BUTTON']);
  await expect(page.getByRole('button', { name: 'Retirados' })).toHaveAttribute('aria-pressed', 'true');
});

test('lo que se va es una copia inerte solo en Plus, y no deja nada', async ({ page, home }) => {
  for (const [level, still, copies] of [['plus', false, 1], ['base', false, 0], ['plus', true, 0]] as const) {
    await page.emulateMedia({ reducedMotion: still ? 'reduce' : 'no-preference' });
    await login(page, home, 'admin', { level });
    await go(page, home, '/');
    await page.evaluate(() => { const w = window as any; w.__out = []; new MutationObserver((ms) => ms.forEach((m) => m.addedNodes.forEach((n) => { if (n instanceof HTMLElement && n.parentElement === document.querySelector('main')?.parentElement && n.tagName !== 'MAIN') w.__out.push([n.inert, n.getAttribute('aria-hidden'), getComputedStyle(n).pointerEvents]); }))).observe(document.body, { childList: true, subtree: true }); });
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click();
    await expect(page.getByRole('button', { name: 'Retirados' })).toBeVisible();
    await page.waitForTimeout(600);
    expect(await page.evaluate(() => (window as any).__out), `${level} ${still}`).toEqual(Array(copies).fill([true, 'true', 'none']));
    expect(await page.locator('main').evaluate((m) => m.parentElement!.querySelectorAll(':scope > [inert]').length), `${level} ${still}`).toBe(0);
  }
});

test('el título se parte al entrar; el nombre accesible es el entero y luego vuelve a ser texto', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/');
  await page.evaluate(() => { (window as any).__h = []; new MutationObserver(() => { const h = document.querySelector('main h1'); if (h) (window as any).__h.push([h.querySelectorAll('i').length, h.querySelector('.viewer-only')?.textContent ?? null, h.querySelector('[aria-hidden]') !== null]); }).observe(document.body, { childList: true, subtree: true }); });
  await section(page, 'Operación').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Salud', exact: true })).toBeVisible();
  await page.waitForTimeout(1200);
  const h = await page.evaluate(() => (window as any).__h as [number, string | null, boolean][]);
  expect(h.some(([n, t, or]) => n === 5 && t === 'Salud' && or)).toBe(true);
  expect(await page.locator('main h1').evaluate((x) => [x.childElementCount, x.textContent!.trim()])).toEqual([0, 'Salud']);
});

test('el indicador viaja a la sección elegida y entre vistas, y queda exacto', async ({ page, home }) => {
  await page.addInitScript(records);
  await login(page, home);
  await go(page, home, '/');
  const low = (sel: string) => page.evaluate((s) => { const n = document.querySelector(s)!, v = n.querySelector('.traveler')!.getBoundingClientRect(), a = n.querySelector('[aria-current]')!.getBoundingClientRect(); return Math.abs(v.left - a.left) + Math.abs(v.width - a.width); }, sel);
  await clean(page);
  await section(page, 'Red').click();
  await expect.poll(async () => (await views(page)).filter((x) => x.el === 'traveler').length).toBe(1);
  await expect.poll(() => low('.sections')).toBeLessThan(2); // where it lands, however loaded the machine
  await clean(page);
  await page.getByRole('navigation', { name: 'Vistas' }).getByRole('link', { name: 'Wi-Fi' }).click();
  await expect.poll(async () => (await views(page)).filter((x) => x.el === 'traveler').length).toBe(1);
  await expect.poll(() => low('.views')).toBeLessThan(2); // where it lands, however loaded the machine
  await page.setViewportSize({ width: 800, height: 1000 });
  await expect.poll(() => low('.sections')).toBeLessThan(2);
});

test('las gráficas se trazan y las cifras ruedan hasta su lectura; el lector de pantalla oye la lectura', async ({ page, home }) => {
  await page.addInitScript(records);
  await login(page, home);
  await go(page, home, '/');
  await page.waitForTimeout(1500);
  await clean(page);
  await section(page, 'Operación').click();
  await page.waitForTimeout(1300);
  expect((await views(page)).some((x) => /\bstrip\b/.test(x.el) && x.props.includes('transform'))).toBe(true);
  await clean(page);
  await page.getByRole('navigation', { name: 'Vistas' }).getByRole('link', { name: 'Métricas' }).click();
  await page.waitForTimeout(1300);
  expect((await views(page)).some((x) => /\btraces\b/.test(x.el))).toBe(true);
  await expect(page.locator('.floorPlan[role=img]').first()).toHaveAttribute('aria-label', /de .* a .*, último/);
  expect(await page.locator('.pt.end').count()).toBeGreaterThan(0);
});

test('el esqueleto tiene la forma de lo que viene y se queda quieto si tarda', async ({ page, home }) => {
  let loose = () => {};
  await page.route('**/api/v1/devices?limit=500', async (r) => { await new Promise<void>((ok) => { loose = ok; }); await r.continue(); });
  await login(page, home);
  await go(page, home, '/devices');
  await expect(page.locator('.skeleton.table[aria-busy=true] .line').first()).toBeVisible();
  await page.waitForTimeout(2200);
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
  loose();
  await expect(page.locator('tbody tr').first()).toBeVisible();
});

test('el telón: la página se abre en círculo y llega mientras tanto', async ({ page, home }) => {
  await page.addInitScript(records);
  await login(page, home, 'admin', { level: 'plus' });
  await page.evaluate(() => sessionStorage.removeItem('tonatiuh.intro'));
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.intro'));
  await page.goto(`${home.base}/operations`);
  await page.locator('.entrance').waitFor();
  await page.locator('.entrance').waitFor({ state: 'detached' });
  const l = await views(page), curtain = l.find((x) => /\bcasco\b/.test(x.el))!;
  expect(curtain.props).toContain('clipPath');
  expect(l.filter((x) => x.opaque && x.tag !== 'I').length).toBeGreaterThan(4);
  await expect.poll(() => page.locator('.casco').evaluate((x) => getComputedStyle(x).clipPath)).toBe('none'); // the curtain lets go of its clip once it ends
});

test('en Base el telón no recorta: el sol se desvanece', async ({ page, home }) => {
  await page.addInitScript(records);
  await login(page, home);
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.intro'));
  await page.goto(`${home.base}/operations`);
  await page.locator('.entrance').waitFor();
  await page.locator('.entrance').waitFor({ state: 'detached' });
  const l = await views(page);
  expect(l.some((x) => x.props.includes('clipPath'))).toBe(false);
  expect(l.some((x) => /\bentrance\b/.test(x.el) && x.opaque)).toBe(true);
});

test('Plus desenfoca lo que llega y cruza una luz; Base no tiene ni la capa', async ({ page, home }) => {
  await page.addInitScript(records);
  for (const level of ['base', 'plus'] as const) {
    await login(page, home, 'admin', { level });
    await go(page, home, '/');
    await page.waitForTimeout(1500);
    await clean(page);
    await section(page, 'Equipos').click();
    await page.waitForTimeout(1300);
    const l = await views(page);
    expect(l.some((x) => x.props.includes('filter')), level).toBe(level === 'plus');
    expect(l.some((x) => /\blight\b/.test(x.el)), level).toBe(level === 'plus');
    expect(await page.locator('.light').count(), level).toBe(level === 'plus' ? 1 : 0);
  }
});

test('trazos y cifras van hacia su lectura, nunca al revés', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations');
  await page.waitForTimeout(1500);
  await page.evaluate(() => { const w = window as any, y = (e: Element | null, i: number) => (e ? Number(getComputedStyle(e).transform.split(',')[i]?.replace(')', '') ?? 0) : null); w.__m = []; const t0 = performance.now(), f = () => { const tr = document.querySelector('.traces'), d = [...document.querySelectorAll('main .strip')].find((x) => !(x as HTMLElement).style.transform.includes('(0%)')) ?? null; if (tr && d) w.__m.push([y(tr, 4), y(d, 5)]); if (performance.now() - t0 < 1500) requestAnimationFrame(f); }; f(); ([...document.querySelectorAll('nav[aria-label=Vistas] a')].find((a) => a.textContent === 'Métricas') as HTMLElement).click(); });
  await page.waitForTimeout(1800);
  const m = await page.evaluate(() => (window as any).__m as [number, number][]), end = m.at(-1)!;
  const anim = m.findIndex(([t]) => t < -50); // already started: the stroke comes from the left
  expect(anim).toBeGreaterThanOrEqual(0);
  for (const c of [0, 1] as const) { const d = m.slice(anim).map((x) => Math.abs(x[c] - end[c])); for (let i = 1; i < d.length; i++) expect(d[i]!, `columna ${c}, cuadro ${i}`).toBeLessThanOrEqual(d[i - 1]! + 0.5); expect(d[0]!).toBeGreaterThan(5); }
});
