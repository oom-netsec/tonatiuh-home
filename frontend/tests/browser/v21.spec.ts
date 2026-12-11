// Contrato 1.21: Salud dice cuando un conector pasa de la mitad de su tope de lectura, con el texto del núcleo, en su idioma.
import { login, expect, go, test } from './base';

for (const [language, what, review] of [
  ['es', 'La entrega más grande de «tplink» fue de 700 KB: más de la mitad de su tope (1,024 KB)', 'subir su readingKb en connectors.yaml'],
  ['en', 'The largest delivery from “tplink” was 700 KB: over half its cap (1,024 KB)', 'raise its readingKb in connectors.yaml'],
] as const) test(`${language}: conector_cerca_tope en Salud con conector, KB y tope`, async ({ page, home }) => {
  await home.sim({ silence: true, nearConnector: true });
  await login(page, home, 'admin', { language });
  await go(page, home, '/operations');
  const h = page.locator('ul.hall li', { hasText: what });
  await expect(h).toHaveCount(1);
  await expect(h).toContainText(review);
});

for (const [language, expected] of [['es', /^\$\d{1,3}(,\d{3})*\.\d{2}$/], ['en', /^MX\$\d{1,3}(,\d{3})*\.\d{2}$/]] as const)
  test(`${language}: lo que cuesta la energía va en pesos con el formato del idioma`, async ({ page, home }) => {
    await home.sim({ silence: true });
    await page.addInitScript(() => localStorage.setItem('tonatiuh.power.price', '3.5'));
    await login(page, home, 'admin', { language });
    await go(page, home, '/operations/power');
    const costs = page.locator('.figures > div').nth(2).locator('dd');
    await expect(costs).toHaveText(expected);
  });
