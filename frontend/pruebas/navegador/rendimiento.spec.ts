// Rendimiento: corre al final, sola (proyecto «rendimiento» en playwright.config.ts), porque mide tareas largas y con otras pruebas a la vez la máquina compartida las alarga.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, test, type Casa } from './base';

const FILAS = (n: number) => [
  { t: 'igual', a: 'hostname SW', b: 'hostname SW' }, { t: 'igual', a: 'interface GigabitEthernet0/1', b: 'interface GigabitEthernet0/1' }, { t: 'cambia', a: ' switchport access vlan 1', b: ' switchport access vlan 20' },
  { t: 'igual', a: 'enable secret ‹oculto 3fa1›', b: 'enable secret ‹oculto 3fa1›' }, { t: 'agrega', a: null, b: ' VLAN de visitas' }, ...Array.from({ length: n }, (_, k) => ({ t: 'igual', a: `linea ${k}`, b: `linea ${k}` })), { t: 'quita', a: 'vlan 99 final', b: null },
].map((f, i) => ({ ...f, na: f.a === null ? null : i + 1, nb: f.b === null ? null : i + 1 }));
async function abre(page: Page, casa: Casa, filas = FILAS(200)) {
  await page.route('**/api/v1/respaldos/switch/comparar?*', (r) => r.fulfill({ json: { a: '20261122-120004', b: '20261129-120003', filas, cuenta: { igual: filas.length - 3, cambia: 1, quita: 1, agrega: 1 } } }));
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=20261129-120003');
  await page.getByRole('search').waitFor();
}
const campo = (p: Page) => p.getByRole('textbox', { name: 'Buscar en las dos' });
const dicho = (p: Page) => p.locator('#dicho-busca');

test('8,000 líneas en un teléfono lento: teclear, filtrar y saltar al final sin trabarse', async ({ page, casa }) => {
  test.setTimeout(120_000);
  const filas = [...FILAS(0), ...Array.from({ length: 8000 }, (_, k) => ({ t: k % 9 ? 'igual' : 'cambia', a: `    "clave_${k}": "valor ${k}",`, b: `    "clave_${k}": "valor ${k % 9 ? k : -k}",`, na: k + 9, nb: k + 9 }))];
  await page.setViewportSize({ width: 390, height: 844 });
  await abre(page, casa, filas as never);
  await page.waitForTimeout(3000);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  await page.evaluate(() => { (window as any).largas = []; new PerformanceObserver((l) => { for (const e of l.getEntries()) (window as any).largas.push(Math.round(e.duration)); }).observe({ type: 'longtask' }); });
  await campo(page).pressSequentially('valor', { delay: 40 });
  await expect(dicho(page)).toContainText(/5,?000 a la izquierda/, { timeout: 20_000 });
  await page.keyboard.press('Shift+Enter'); // al último
  await expect(page.locator('.r.aqui .h').first()).toBeInViewport({ timeout: 20_000 });
  await page.waitForTimeout(800);
  await expect(page.locator('.r.aqui')).toBeInViewport(); // y ahí se queda
  expect(await page.locator('.r').count()).toBeLessThan(1000);
  await page.locator('.lineas').evaluate((e) => e.scrollTo(0, 0));
  await expect(page.locator('.r[data-i="0"]')).toBeInViewport();
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await page.waitForTimeout(1500);
  await page.getByRole('button', { name: 'Solo lo que coincide' }).click();
  await page.waitForTimeout(3000);
  const largas: number[] = await page.evaluate(() => (window as any).largas);
  console.log('tareas largas', JSON.stringify(largas.sort((a, b) => b - a).slice(0, 6)));
  expect(Math.max(0, ...largas)).toBeLessThan(700);
});
