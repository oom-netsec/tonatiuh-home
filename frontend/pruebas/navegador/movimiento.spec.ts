// La coreografía: piezas que llegan en cascada, trazos, cifras, indicador y telón. Y sus límites: legible pronto, quieta después.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, uid } from './base';

const seccion = (page: Page, n: string) => page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: n });
// Anota cada animación que nace: quién, cuándo termina y qué mueve.
const anota = () => {
  const w = window as any, a = Element.prototype.animate;
  w.__anim = [];
  Element.prototype.animate = function (this: Element, k: any, o: any) {
    const x = a.call(this, k, o), t = x.effect!.getComputedTiming();
    w.__anim.push({ t: performance.now(), el: this.className?.toString() || this.tagName, tag: this.tagName, delay: Number(t.delay), fin: Number(t.endTime), props: [...new Set((x.effect as KeyframeEffect).getKeyframes().flatMap((f) => Object.keys(f)))], opaca: JSON.stringify(k).includes('"opacity":0') });
    return x;
  };
};
const vistas = (page: Page) => page.evaluate(() => (window as any).__anim as { t: number; el: string; tag: string; delay: number; fin: number; props: string[]; opaca: boolean }[]);
const limpia = (page: Page) => page.evaluate(() => { (window as any).__anim.length = 0; });

for (const [ancho, alto] of [[390, 844], [834, 1194], [1194, 834], [1920, 1080]] as const)
  test(`cascada al cambiar de sección a ${ancho}×${alto}: escalonada, completa antes de 700 ms y sin nada vivo después`, async ({ page, casa }) => {
    await page.setViewportSize({ width: ancho, height: alto });
    await page.addInitScript(anota);
    await casa.sim({ silencio: true });
    await entrar(page, casa);
    await ir(page, casa, '/');
    await page.waitForTimeout(1500);
    for (const s of ['Equipos', 'Operación', 'Ajustes']) {
      await limpia(page);
      await seccion(page, s).click();
      await page.waitForTimeout(1500);
      const l = (await vistas(page)).filter((x) => x.opaca && x.tag !== 'I');
      expect(l.length, s).toBeGreaterThan(2);
      expect(new Set(l.map((x) => x.delay)).size, s).toBeGreaterThan(2);
      expect(l.length, s).toBeLessThanOrEqual(30); // Base: pocas capas
      expect(Math.max(...l.map((x) => x.fin)), s).toBeLessThanOrEqual(700);
    }
    await page.waitForTimeout(800);
    expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
  });

test('volver a una página ya vista es más corto', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await entrar(page, casa);
  await ir(page, casa, '/');
  const dura = async (s: string) => { await limpia(page); await seccion(page, s).click(); await page.waitForTimeout(1300); return Math.max(...(await vistas(page)).filter((x) => x.opaca).map((x) => x.fin)); };
  const primera = await dura('Equipos');
  await dura('Ajustes');
  expect(await dura('Equipos')).toBeLessThan(primera * 0.7);
});

test('un dato vivo no reanima la página: solo rueda su cifra', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(3000);
  await limpia(page);
  await casa.sim({ evento: 'estado', datos: { equipo: uid(12), estado: 'caido', desde: new Date().toISOString() } });
  await casa.sim({ evento: 'fuente', datos: { id: 'host', estado: 'aviso', ultimaBuena: null, error: 'x', cadaS: 60 } });
  await page.waitForTimeout(1500);
  expect(await vistas(page)).toEqual([]);
});

test('un estado que cambia lo acusa una vez', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await page.waitForTimeout(2500);
  await limpia(page);
  await casa.sim({ evento: 'estado', datos: { equipo: uid(12), estado: 'caido', desde: new Date().toISOString() } });
  await expect.poll(async () => (await vistas(page)).length).toBe(1);
  expect((await vistas(page))[0]).toMatchObject({ tag: 'svg' });
});

test('se puede tocar desde el primer momento, en Base y en Plus', async ({ page, casa }) => {
  for (const nivel of ['base', 'plus']) {
    await entrar(page, casa, 'admin', { nivel });
    await ir(page, casa, '/');
    await page.evaluate(() => { const l = [...document.querySelectorAll('nav[aria-label=Secciones] a')].find((a) => a.textContent!.includes('Equipos')) as HTMLElement; l.click(); });
    // con el ratón de verdad y sin la espera de Playwright, que aguarda a que todo se asiente
    const b = await (await page.waitForFunction(() => { const x = [...document.querySelectorAll('button')].find((y) => y.textContent!.trim() === 'Retirados')?.getBoundingClientRect(); return x?.width ? { x: x.left + x.width / 2, y: x.top + x.height / 2, vivas: document.getAnimations().length } : null; }, null, { polling: 5 })).jsonValue();
    expect(b!.vivas, nivel).toBeGreaterThan(3); // a media coreografía
    await page.mouse.click(b!.x, b!.y);
    await expect(page.getByRole('button', { name: 'Retirados' })).toHaveAttribute('aria-pressed', 'true');
  }
});

test('el título se parte al entrar; el nombre accesible es el entero y luego vuelve a ser texto', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/');
  await page.evaluate(() => { (window as any).__h = []; new MutationObserver(() => { const h = document.querySelector('main h1'); if (h) (window as any).__h.push([h.querySelectorAll('i').length, h.querySelector('.solo-lector')?.textContent ?? null, h.querySelector('[aria-hidden]') !== null]); }).observe(document.body, { childList: true, subtree: true }); });
  await seccion(page, 'Operación').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Salud', exact: true })).toBeVisible();
  await page.waitForTimeout(1200);
  const h = await page.evaluate(() => (window as any).__h as [number, string | null, boolean][]);
  expect(h.some(([n, t, o]) => n === 5 && t === 'Salud' && o)).toBe(true);
  expect(await page.locator('main h1').evaluate((x) => [x.childElementCount, x.textContent!.trim()])).toEqual([0, 'Salud']);
});

test('el indicador viaja a la sección elegida y entre vistas, y queda exacto', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await entrar(page, casa);
  await ir(page, casa, '/');
  const bajo = (sel: string) => page.evaluate((s) => { const n = document.querySelector(s)!, v = n.querySelector('.viajero')!.getBoundingClientRect(), a = n.querySelector('[aria-current]')!.getBoundingClientRect(); return Math.abs(v.left - a.left) + Math.abs(v.width - a.width); }, sel);
  await limpia(page);
  await seccion(page, 'Red').click();
  await expect.poll(async () => (await vistas(page)).filter((x) => x.el === 'viajero').length).toBe(1);
  await page.waitForTimeout(700);
  expect(await bajo('.secciones')).toBeLessThan(2);
  await limpia(page);
  await page.getByRole('navigation', { name: 'Vistas' }).getByRole('link', { name: 'Wi-Fi' }).click();
  await expect.poll(async () => (await vistas(page)).filter((x) => x.el === 'viajero').length).toBe(1);
  await page.waitForTimeout(700);
  expect(await bajo('.vistas')).toBeLessThan(2);
  await page.setViewportSize({ width: 800, height: 1000 });
  await page.waitForTimeout(300);
  expect(await bajo('.secciones')).toBeLessThan(2);
});

test('las gráficas se trazan y las cifras ruedan hasta su lectura; el lector de pantalla oye la lectura', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await entrar(page, casa);
  await ir(page, casa, '/');
  await page.waitForTimeout(1500);
  await limpia(page);
  await seccion(page, 'Operación').click();
  await page.waitForTimeout(1300);
  expect((await vistas(page)).some((x) => /\btira\b/.test(x.el) && x.props.includes('transform'))).toBe(true);
  await limpia(page);
  await page.getByRole('navigation', { name: 'Vistas' }).getByRole('link', { name: 'Métricas' }).click();
  await page.waitForTimeout(1300);
  expect((await vistas(page)).some((x) => /\btraza\b/.test(x.el))).toBe(true);
  await expect(page.locator('.plano[role=img]').first()).toHaveAttribute('aria-label', /de .* a .*, último/);
  expect(await page.locator('.pto.fin').count()).toBeGreaterThan(0);
});

test('el esqueleto tiene la forma de lo que viene y se queda quieto si tarda', async ({ page, casa }) => {
  let suelta = () => {};
  await page.route('**/api/v1/equipos?limite=500', async (r) => { await new Promise<void>((ok) => { suelta = ok; }); await r.continue(); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos');
  await expect(page.locator('.esqueleto.tabla[aria-busy=true] .renglon').first()).toBeVisible();
  await page.waitForTimeout(2200);
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0);
  suelta();
  await expect(page.locator('tbody tr').first()).toBeVisible();
});

test('el telón: la página se abre en círculo y llega mientras tanto', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await entrar(page, casa, 'admin', { nivel: 'plus' });
  await page.evaluate(() => sessionStorage.removeItem('tonatiuh.entrada'));
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.entrada'));
  await page.goto(`${casa.base}/operacion`);
  await page.locator('.entrada').waitFor();
  await page.locator('.entrada').waitFor({ state: 'detached' });
  const l = await vistas(page), telon = l.find((x) => /\bcasco\b/.test(x.el))!;
  expect(telon.props).toContain('clipPath');
  expect(l.filter((x) => x.opaca && x.tag !== 'I').length).toBeGreaterThan(4);
  expect(await page.locator('.casco').evaluate((x) => getComputedStyle(x).clipPath)).toBe('none');
});

test('en Base el telón no recorta: el sol se desvanece', async ({ page, casa }) => {
  await page.addInitScript(anota);
  await entrar(page, casa);
  await page.addInitScript(() => sessionStorage.removeItem('tonatiuh.entrada'));
  await page.goto(`${casa.base}/operacion`);
  await page.locator('.entrada').waitFor();
  await page.locator('.entrada').waitFor({ state: 'detached' });
  const l = await vistas(page);
  expect(l.some((x) => x.props.includes('clipPath'))).toBe(false);
  expect(l.some((x) => /\bentrada\b/.test(x.el) && x.opaca)).toBe(true);
});

test('Plus desenfoca lo que llega y cruza una luz; Base no tiene ni la capa', async ({ page, casa }) => {
  await page.addInitScript(anota);
  for (const nivel of ['base', 'plus'] as const) {
    await entrar(page, casa, 'admin', { nivel });
    await ir(page, casa, '/');
    await page.waitForTimeout(1500);
    await limpia(page);
    await seccion(page, 'Equipos').click();
    await page.waitForTimeout(1300);
    const l = await vistas(page);
    expect(l.some((x) => x.props.includes('filter')), nivel).toBe(nivel === 'plus');
    expect(l.some((x) => /\bluz\b/.test(x.el)), nivel).toBe(nivel === 'plus');
    expect(await page.locator('.luz').count(), nivel).toBe(nivel === 'plus' ? 1 : 0);
  }
});

test('trazos y cifras van hacia su lectura, nunca al revés', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.waitForTimeout(1500);
  await page.evaluate(() => { const w = window as any, y = (e: Element | null, i: number) => (e ? Number(getComputedStyle(e).transform.split(',')[i]?.replace(')', '') ?? 0) : null); w.__m = []; const t0 = performance.now(), f = () => { const tr = document.querySelector('.traza'), d = [...document.querySelectorAll('main .tira')].find((x) => !(x as HTMLElement).style.transform.includes('(0%)')) ?? null; if (tr && d) w.__m.push([y(tr, 4), y(d, 5)]); if (performance.now() - t0 < 1500) requestAnimationFrame(f); }; f(); ([...document.querySelectorAll('nav[aria-label=Vistas] a')].find((a) => a.textContent === 'Métricas') as HTMLElement).click(); });
  await page.waitForTimeout(1800);
  const m = await page.evaluate(() => (window as any).__m as [number, number][]), fin = m.at(-1)!;
  const anim = m.findIndex(([t]) => t < -50); // ya empezó: el trazo sale de la izquierda
  expect(anim).toBeGreaterThanOrEqual(0);
  for (const c of [0, 1] as const) { const d = m.slice(anim).map((x) => Math.abs(x[c] - fin[c])); for (let i = 1; i < d.length; i++) expect(d[i]!, `columna ${c}, cuadro ${i}`).toBeLessThanOrEqual(d[i - 1]! + 0.5); expect(d[0]!).toBeGreaterThan(5); }
});
