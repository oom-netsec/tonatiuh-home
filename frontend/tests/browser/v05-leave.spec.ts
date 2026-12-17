// Plus: the old page leaves as a copy that looks like it, down to what was typed, the camera's frame and the 3D plan.
import type { Page } from '@playwright/test';
import { login, expect, go, test } from './base';

// The copy is held at its first frame, as it looks the moment the page changes.
const holds = (page: Page) => page.evaluate(() => { const f = Element.prototype.animate; Element.prototype.animate = function (this: Element, k: any, o: any) { const a = f.call(this, k, o); if (this.parentElement?.classList.contains('leaving')) a.pause(); return a; }; });
const leaves = async (page: Page) => { await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Ajustes' }).click(); await expect(page.locator('.leaving')).toHaveCount(1); };

test('the copy keeps what was typed, ticked and chosen', async ({ page, home }) => {
  await login(page, home, 'admin', { level: 'plus' });
  await go(page, home, '/devices');
  await page.waitForTimeout(1000);
  // set on the elements, not on their attributes: what is on screen
  const had = await page.evaluate(() => [...document.querySelectorAll('main input, main textarea, main select')].map((e, i) => {
    if (e instanceof HTMLSelectElement) { e.selectedIndex = e.options.length - 1; return e.value; }
    const x = e as HTMLInputElement;
    if (x.type === 'checkbox' || x.type === 'radio') { x.checked = !x.checked; return x.checked; }
    x.value = `typed ${i}`; return x.value;
  }));
  expect(had.length).toBeGreaterThan(3);
  await holds(page);
  await leaves(page);
  expect(await page.locator('.leaving').evaluate((l) => [...l.querySelectorAll('input, textarea, select')].map((e) => { const x = e as HTMLInputElement; return x.type === 'checkbox' || x.type === 'radio' ? x.checked : x.value; }))).toEqual(had);
});

const lit = (c: HTMLCanvasElement) => { const d = c.getContext('2d')!.getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 3; i < d.length; i += 4) if (d[i]) n++; return n / (c.width * c.height); };

test('a camera leaves with its frame, not a hole', async ({ page, home }) => {
  await login(page, home, 'admin', { level: 'plus' });
  await go(page, home, '/cameras');
  await page.locator('main video').first().waitFor({ state: 'attached' });
  await page.waitForTimeout(1500);
  // a frame of solid red in the first camera
  await page.evaluate(async () => {
    const c = Object.assign(document.createElement('canvas'), { width: 64, height: 48 }), x = c.getContext('2d')!;
    const paint = () => { x.fillStyle = '#f00'; x.fillRect(0, 0, 64, 48); requestAnimationFrame(paint); };
    paint();
    const v = document.querySelector('main video') as HTMLVideoElement;
    v.srcObject = c.captureStream(30);
    await v.play();
    while (v.readyState < 2) await new Promise((r) => setTimeout(r, 20));
  });
  const boxes = await page.locator('main video').evaluateAll((l) => l.map((v) => { const r = v.getBoundingClientRect(); return [Math.round(r.x), Math.round(r.y), Math.round(r.width), Math.round(r.height)]; }));
  await holds(page);
  await leaves(page);
  // the cameras without a frame leave a surface of their size, not a hole
  expect(await page.locator('.leaving canvas').evaluateAll((l) => l.map((v) => { const r = v.getBoundingClientRect(); return [Math.round(r.x), Math.round(r.y), Math.round(r.width), Math.round(r.height)]; }))).toEqual(boxes);
  const out = await page.locator('.leaving').evaluate((l, f) => {
    const c = l.querySelector('canvas') as HTMLCanvasElement | null;
    if (!c) return { videos: l.querySelectorAll('video').length, canvas: null };
    const [r, g, b] = c.getContext('2d')!.getImageData(c.width >> 1, c.height >> 1, 1, 1).data;
    return { videos: l.querySelectorAll('video').length, canvas: [r, g, b], lit: new Function(`return ${f}`)()(c) };
  }, lit.toString());
  expect(out).toEqual({ videos: 0, canvas: [255, 0, 0], lit: 1 });
});

test('the 3D plan leaves drawn, not blank', async ({ page, home }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await login(page, home, 'admin', { level: '3d' });
  await go(page, home, '/');
  await page.locator('.home canvas').waitFor({ timeout: 15_000 });
  await page.waitForTimeout(2500);
  await holds(page);
  await leaves(page);
  const lit = await page.locator('.leaving canvas').first().evaluate((c: HTMLCanvasElement) => { const d = c.getContext('2d')!.getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 3; i < d.length; i += 4) if (d[i]) n++; return n / (c.width * c.height); });
  expect(lit).toBeGreaterThan(0.05);
});
