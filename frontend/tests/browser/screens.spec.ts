// Every view at every size: nothing overflows, nothing is cut in the controls, and accessible per axe (WCAG AA).
import AxeBuilder from '@axe-core/playwright';
import { login, expect, go, send, ROUTES, test } from './base';

const SIZES = [['teléfono', 390, 844], ['iPad vertical', 834, 1194], ['iPad horizontal', 1194, 834], ['iPad Pro horizontal', 1366, 1024], ['1080p', 1920, 1080], ['4K', 3840, 2160]] as const;
for (const [n, width, height] of SIZES) {
  test(`nada se desborda: ${n} ${width}×${height}`, async ({ page, home }) => {
    test.setTimeout(180_000);
    await page.setViewportSize({ width, height });
    await login(page, home);
    const badStreams: string[] = [];
    for (const r of ROUTES) {
      await go(page, home, r);
      await page.waitForTimeout(350);
      badStreams.push(...(await page.evaluate((path) => {
        const q: string[] = [], an = document.documentElement.clientWidth;
        if (document.documentElement.scrollWidth > an) q.push(`${path}: la página mide ${document.documentElement.scrollWidth} y la pantalla ${an}`);
        const slides = (e: Element | null): boolean => { for (let x = e; x && x !== document.body; x = x.parentElement) { const or = getComputedStyle(x); if (/auto|scroll|hidden|clip/.test(or.overflowX)) return true; } return false; };
        for (const e of document.querySelectorAll('button, a, input, select, h1, h2, h3, dt, dd, td, p')) {
          const b = e.getBoundingClientRect();
          if (!b.width || slides(e) || e.closest('.viewer-only, .site, .skip')) continue;
          if (b.right > an + 1 || b.left < -1) q.push(`${path}: ${e.tagName} «${(e.textContent ?? '').trim().slice(0, 30)}» de ${Math.round(b.left)} a ${Math.round(b.right)}`);
        }
        // buttons overlapping each other
        const bs = [...document.querySelectorAll('main button, main a.button, header button, header a')].filter((e) => !e.closest('.site, .svelte-flow, .home, .controls, .rail, .map, .viewer-only, .tiles thead') && !e.classList.contains('touches') && !e.classList.contains('skip')).map((e) => ({ e, b: e.getBoundingClientRect() })).filter((x) => x.b.width && getComputedStyle(x.e).visibility !== 'hidden');
        for (let i = 0; i < bs.length; i++) for (let j = i + 1; j < bs.length; j++) {
          const [a, c] = [bs[i]!, bs[j]!];
          if (a.e.contains(c.e) || c.e.contains(a.e)) continue;
          const fixed = (x: Element) => !!x.closest('header');
          if (fixed(a.e) !== fixed(c.e)) continue;
          const w = Math.min(a.b.right, c.b.right) - Math.max(a.b.left, c.b.left), h = Math.min(a.b.bottom, c.b.bottom) - Math.max(a.b.top, c.b.top);
          if (w > 2 && h > 2) q.push(`${path}: «${a.e.textContent?.trim().slice(0, 20)}» encima de «${c.e.textContent?.trim().slice(0, 20)}»`);
        }
        return q;
      }, r)));
    }
    expect(badStreams).toEqual([]);
  });
}

for (const theme of ['gold', 'ivory'] as const) {
  for (const [n, width, height] of [['iPad', 834, 1194], ['1080p', 1920, 1080]] as const) {
    test(`accesible (axe, AA): tema ${theme}, ${n}`, async ({ page, home }) => {
      test.setTimeout(240_000);
      await page.setViewportSize({ width, height });
      await login(page, home, 'admin', { theme, reduceMotion: true });
      const badStreams: string[] = [];
      for (const r of ROUTES) {
        await go(page, home, r);
        await page.waitForTimeout(500);
        const a = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze();
        for (const v of a.violations) badStreams.push(`${r}: ${v.id} ×${v.nodes.length} ${v.nodes[0]?.target} — ${v.nodes[0]?.failureSummary?.split('\n')[1]?.slice(0, 160)}`);
      }
      expect(badStreams).toEqual([]);
    });
  }
}

test('accesible: entrada de usuario y diálogos', async ({ page, home }) => {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await page.goto(home.base);
  await page.getByRole('button', { name: 'Entrar' }).waitFor();
  await page.waitForTimeout(900);
  const checks = async () => (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${v.id} ${v.nodes[0]?.target}`);
  expect(await checks()).toEqual([]);
  await login(page, home, 'admin', { reduceMotion: true });
  await go(page, home, '/network/switch');
  await page.keyboard.press('Control+k');
  expect(await checks()).toEqual([]);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: /^Gi0\/10/ }).first().click();
  await send(page, 'Acciones rápidas', 'Reiniciar PoE');
  await expect(page.getByRole('dialog')).toBeVisible();
  expect(await checks()).toEqual([]);
});
