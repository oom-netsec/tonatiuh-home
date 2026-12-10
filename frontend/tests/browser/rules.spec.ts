// Lujo en cualquier aparato: las reglas del §9, medidas en el navegador.
import { login, expect, go, ROUTES, test } from './base';

test('CSP estricta: ninguna vista la viola ni pide nada de fuera', async ({ page, home, complaints }) => {
  test.setTimeout(150_000);
  const away: string[] = [];
  page.on('request', (r) => { if (!r.url().startsWith(home.base) && !r.url().startsWith('blob:')) away.push(r.url()); });
  await page.addInitScript(() => document.addEventListener('securitypolicyviolation', (e) => console.error(`CSP ${e.violatedDirective} ${e.blockedURI} ${e.sourceFile}`)));
  await login(page, home);
  for (const r of ROUTES) { await go(page, home, r); await page.waitForTimeout(250); }
  await go(page, home, '/network');
  await page.getByRole('button', { name: 'Acomodar' }).click(); // ELK en su trabajador
  await expect(page.getByRole('button', { name: 'Guardar borrador' })).toBeEnabled();
  expect(complaints).toEqual([]);
  expect(away).toEqual([]);
});

test('Base no pide WebGL en ninguna vista', async ({ page, home }) => {
  test.setTimeout(120_000);
  await page.addInitScript(() => {
    const g = HTMLCanvasElement.prototype.getContext;
    (window as any).__gl = [];
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, t: string, ...a: unknown[]) { if (/webgl/.test(t)) (window as any).__gl.push(t); return (g as any).call(this, t, ...a); } as typeof g;
  });
  await login(page, home);
  for (const r of ROUTES) { await go(page, home, r); expect(await page.evaluate(() => (window as any).__gl), r).toEqual([]); }
});

// Cuenta cuadros pedidos y animaciones vivas.
const count = () => {
  const w = window as any, raf = window.requestAnimationFrame.bind(window);
  w.__raf = 0;
  window.requestAnimationFrame = (f) => { w.__raf++; return raf(f); };
};
for (const [path, prefs] of [['/', {}], ['/', { level: 'plus' }], ['/', { level: 'auto' }], ['/', { level: '3d' }], ['/network', {}], ['/network/switch', {}], ['/operations/timeline', {}], ['/wall', {}]] as const) {
  test(`quieto = cero: ${path} ${(prefs as any).level ?? 'base'} 10 s sin pedir cuadros ni animar`, async ({ page, home }) => {
    await page.addInitScript(count);
    await home.sim({ silence: true });
    await login(page, home, 'admin', prefs);
    await go(page, home, path);
    // la entrada y la única ola de luz terminan: se espera a que acaben (con la máquina cargada tardan más de 8.5 s)
    await expect.poll(() => page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running').length), { timeout: 30_000, intervals: [500] }).toBe(0);
    // y lo que se mueve con requestAnimationFrame (el 3D): hasta un segundo entero sin pedir un cuadro
    await expect.poll(async () => { await page.evaluate(() => ((window as any).__raf = 0)); await page.waitForTimeout(1000); return page.evaluate(() => (window as any).__raf); }, { timeout: 30_000, intervals: [0] }).toBe(0);
    await page.evaluate(() => ((window as any).__raf = 0));
    await page.waitForTimeout(10_000);
    const r = await page.evaluate(() => ({ raf: (window as any).__raf, live: document.getAnimations().filter((a) => a.playState === 'running').length }));
    expect(r).toEqual({ raf: 0, live: 0 });
  });
}

for (const [level, allowed] of [['base', ['clipPath', 'opacity', 'transform']], ['plus', ['clipPath', 'filter', 'opacity', 'transform']]] as const)
  test(`al entrar, navegar y con tráfico, ${level} solo anima ${allowed.join(', ')}`, async ({ page, home }) => {
    test.setTimeout(90_000);
    await page.addInitScript(() => {
      const w = window as any;
      w.__props = new Set<string>(JSON.parse(sessionStorage.getItem('__props') ?? '[]'));
      const looks = () => {
        for (const a of document.getAnimations()) {
          const e = a.effect as KeyframeEffect | null;
          // El grupo de la transición de vista lleva animation:none; el resto debe cumplir.
          for (const k of e?.getKeyframes() ?? []) for (const p of Object.keys(k)) if (!['offset', 'computedOffset', 'easing', 'composite', 'transformOrigin'].includes(p)) w.__props.add(`${p}`);
        }
        sessionStorage.setItem('__props', JSON.stringify([...w.__props]));
        setTimeout(looks, 15);
      };
      looks();
    });
    await login(page, home, 'admin', { level });
    await page.evaluate(() => sessionStorage.removeItem('tonatiuh.intro'));
    await go(page, home, '/');
    await page.waitForTimeout(3500);
    for (const n of ['Red', 'Equipos', 'Operación', 'Ajustes', 'Casa']) { await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: n }).click(); await page.waitForTimeout(900); }
    await page.getByRole('button', { name: /Planta baja/ }).click();
    await page.waitForTimeout(600);
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click();
    await page.getByRole('link', { name: /Televisión/ }).click();
    await page.waitForTimeout(800);
    await page.getByRole('button', { name: 'Retirar' }).click();
    await page.waitForTimeout(500);
    const props = await page.evaluate(() => [...(window as any).__props].sort());
    expect(props.filter((p) => !(allowed as readonly string[]).includes(p))).toEqual([]);
    expect(props).toContain('transform');
  });

test('prefers-reduced-motion: sin entrada y sin una sola animación', async ({ browser, home }) => {
  const ctx = await browser.newContext({ reducedMotion: 'reduce' });
  const page = await ctx.newPage();
  await page.goto(home.base);
  await expect(page.locator('.entrance')).toHaveCount(0);
  await login(page, home, 'admin', { level: '3d' });
  await go(page, home, '/');
  expect(await page.evaluate(() => document.documentElement.dataset.level)).toBe('base');
  let live = 0;
  for (let i = 0; i < 20; i++) { live += await page.evaluate(() => document.getAnimations().length); await page.waitForTimeout(120); }
  await page.getByRole('link', { name: 'Equipos' }).click();
  for (let i = 0; i < 10; i++) { live += await page.evaluate(() => document.getAnimations().length); await page.waitForTimeout(40); }
  expect(live).toBe(0);
  await ctx.close();
});

test('la preferencia de la cuenta también quita el movimiento', async ({ page, home }) => {
  await login(page, home, 'admin', { reduceMotion: true });
  await go(page, home, '/');
  await page.waitForTimeout(1500);
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
});

test('20 cuadros lentos bajan de nivel y no se vuelve a subir solo', async ({ page, home }) => {
  await page.addInitScript(() => {
    // Cuadros fingidos: primero fluidos (sube), luego a 60 ms (baja).
    (window as any).__ms = 16;
    let t = 10_000;
    window.requestAnimationFrame = (f) => setTimeout(() => f((t += (window as any).__ms)), 4) as unknown as number;
    const now = performance.now.bind(performance);
    performance.now = () => (now() < 400 ? now() : t);
  });
  await login(page, home, 'admin', { level: 'auto' });
  await go(page, home, '/');
  const level = () => page.evaluate(() => document.documentElement.dataset.level);
  await expect.poll(level, { timeout: 15_000 }).toBe('plus');
  await page.evaluate(() => ((window as any).__ms = 60));
  for (let i = 0; i < 6 && (await level()) !== 'base'; i++) { await page.evaluate(() => (document.querySelector('.floor, .controls .button:last-child') as HTMLElement)?.click()); await page.waitForTimeout(700); }
  await expect.poll(level).toBe('base');
  expect(await page.evaluate(() => localStorage.getItem('tonatiuh.ceiling'))).toBe('base');
  await page.evaluate(() => ((window as any).__ms = 16));
  await page.evaluate(() => (document.querySelector('.floor, .controls .button:last-child') as HTMLElement)?.click());
  await page.waitForTimeout(1500);
  expect(await level()).toBe('base');
});

test('sin WebGL por hardware el automático no pasa de Plus', async ({ page, home }) => {
  await page.addInitScript(() => { const g = HTMLCanvasElement.prototype.getContext; HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, t: string, ...a: unknown[]) { return /webgl/.test(t) ? null : (g as any).call(this, t, ...a); } as typeof g; });
  await login(page, home, 'admin', { level: '3d' });
  await go(page, home, '/');
  await expect(page.locator('.sheet').first()).toBeVisible({ timeout: 10_000 }); // cae a la isométrica
});

test('entrada: ≤ 1.8 s, se salta y sale una vez por sesión', async ({ page, home }) => {
  // Se mide dentro de la página: la espera de Playwright sondea y suma.
  await page.addInitScript(() => { const w = window as any; new MutationObserver(() => { const e = document.querySelector('.entrance'); if (e && !w.__a) w.__a = performance.now(); if (!e && w.__a && !w.__b) w.__b = performance.now(); }).observe(document, { childList: true, subtree: true }); });
  await page.goto(home.base);
  await page.locator('.entrance').waitFor();
  await page.locator('.entrance').waitFor({ state: 'detached' });
  const lasts = await page.evaluate(() => (window as any).__b - (window as any).__a);
  expect(lasts).toBeGreaterThan(1200);
  expect(lasts).toBeLessThan(1800);
  await page.reload();
  await page.getByRole('button', { name: 'Entrar' }).waitFor();
  await expect(page.locator('.entrance')).toHaveCount(0);
  await page.evaluate(() => sessionStorage.clear());
  await page.reload();
  await page.locator('.entrance').waitFor();
  const t1 = Date.now();
  await page.mouse.click(300, 300);
  await page.locator('.entrance').waitFor({ state: 'detached' });
  expect(Date.now() - t1).toBeLessThan(400);
});

test('pestaña oculta: no pide cuadros y suelta la conexión', async ({ page, home }) => {
  await page.addInitScript(count);
  await login(page, home);
  await go(page, home, '/');
  await page.waitForTimeout(6000);
  await page.evaluate(() => { Object.defineProperty(document, 'hidden', { get: () => true, configurable: true }); document.dispatchEvent(new Event('visibilitychange')); (window as any).__raf = 0; });
  await home.sim({ event: 'traffic', data: { when: new Date().toISOString(), ports: [{ port: 'Gi0/1', inBps: 1, outBps: 1 }] } });
  await page.waitForTimeout(1500);
  expect(await page.evaluate(() => ({ raf: (window as any).__raf, live: document.querySelectorAll('.particles i').length && document.getAnimations().filter((a) => ((a.effect as KeyframeEffect)?.target as Element)?.closest('.particles')).length }))).toEqual({ raf: 0, live: 0 });
  await page.waitForTimeout(20_500);
  expect((await home.sim({})).listeners).toBe(0);
});
