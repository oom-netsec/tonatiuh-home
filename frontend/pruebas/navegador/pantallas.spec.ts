// Cada vista en cada tamaño: nada se desborda, nada se corta en los mandos, y accesible según axe (WCAG AA).
import AxeBuilder from '@axe-core/playwright';
import { entrar, expect, ir, mandar, RUTAS, test } from './base';

const TAMANOS = [['teléfono', 390, 844], ['iPad vertical', 834, 1194], ['iPad horizontal', 1194, 834], ['iPad Pro horizontal', 1366, 1024], ['1080p', 1920, 1080], ['4K', 3840, 2160]] as const;
for (const [n, width, height] of TAMANOS) {
  test(`nada se desborda: ${n} ${width}×${height}`, async ({ page, casa }) => {
    test.setTimeout(180_000);
    await page.setViewportSize({ width, height });
    await entrar(page, casa);
    const mal: string[] = [];
    for (const r of RUTAS) {
      await ir(page, casa, r);
      await page.waitForTimeout(350);
      mal.push(...(await page.evaluate((ruta) => {
        const q: string[] = [], an = document.documentElement.clientWidth;
        if (document.documentElement.scrollWidth > an) q.push(`${ruta}: la página mide ${document.documentElement.scrollWidth} y la pantalla ${an}`);
        const desliza = (e: Element | null): boolean => { for (let x = e; x && x !== document.body; x = x.parentElement) { const o = getComputedStyle(x); if (/auto|scroll|hidden|clip/.test(o.overflowX)) return true; } return false; };
        for (const e of document.querySelectorAll('button, a, input, select, h1, h2, h3, dt, dd, td, p')) {
          const b = e.getBoundingClientRect();
          if (!b.width || desliza(e) || e.closest('.solo-lector, .sitio, .saltar')) continue;
          if (b.right > an + 1 || b.left < -1) q.push(`${ruta}: ${e.tagName} «${(e.textContent ?? '').trim().slice(0, 30)}» de ${Math.round(b.left)} a ${Math.round(b.right)}`);
        }
        // botones que se enciman entre sí
        const bs = [...document.querySelectorAll('main button, main a.boton, header button, header a')].filter((e) => !e.closest('.sitio, .svelte-flow, .casa, .mandos, .riel, .mapa, .solo-lector, .fichas thead') && !e.classList.contains('toca') && !e.classList.contains('saltar')).map((e) => ({ e, b: e.getBoundingClientRect() })).filter((x) => x.b.width && getComputedStyle(x.e).visibility !== 'hidden');
        for (let i = 0; i < bs.length; i++) for (let j = i + 1; j < bs.length; j++) {
          const [a, c] = [bs[i]!, bs[j]!];
          if (a.e.contains(c.e) || c.e.contains(a.e)) continue;
          const fijo = (x: Element) => !!x.closest('header');
          if (fijo(a.e) !== fijo(c.e)) continue;
          const w = Math.min(a.b.right, c.b.right) - Math.max(a.b.left, c.b.left), h = Math.min(a.b.bottom, c.b.bottom) - Math.max(a.b.top, c.b.top);
          if (w > 2 && h > 2) q.push(`${ruta}: «${a.e.textContent?.trim().slice(0, 20)}» encima de «${c.e.textContent?.trim().slice(0, 20)}»`);
        }
        return q;
      }, r)));
    }
    expect(mal).toEqual([]);
  });
}

for (const tema of ['oro', 'marfil'] as const) {
  for (const [n, width, height] of [['iPad', 834, 1194], ['1080p', 1920, 1080]] as const) {
    test(`accesible (axe, AA): tema ${tema}, ${n}`, async ({ page, casa }) => {
      test.setTimeout(240_000);
      await page.setViewportSize({ width, height });
      await entrar(page, casa, 'admin', { tema, reducirMovimiento: true });
      const mal: string[] = [];
      for (const r of RUTAS) {
        await ir(page, casa, r);
        await page.waitForTimeout(500);
        const a = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze();
        for (const v of a.violations) mal.push(`${r}: ${v.id} ×${v.nodes.length} ${v.nodes[0]?.target} — ${v.nodes[0]?.failureSummary?.split('\n')[1]?.slice(0, 160)}`);
      }
      expect(mal).toEqual([]);
    });
  }
}

test('accesible: entrada de usuario y diálogos', async ({ page, casa }) => {
  await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await page.goto(casa.base);
  await page.getByRole('button', { name: 'Entrar' }).waitFor();
  await page.waitForTimeout(900);
  const revisa = async () => (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${v.id} ${v.nodes[0]?.target}`);
  expect(await revisa()).toEqual([]);
  await entrar(page, casa, 'admin', { reducirMovimiento: true });
  await ir(page, casa, '/red/switch');
  await page.keyboard.press('Control+k');
  expect(await revisa()).toEqual([]);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: /^Gi0\/10/ }).first().click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  await expect(page.getByRole('dialog')).toBeVisible();
  expect(await revisa()).toEqual([]);
});
