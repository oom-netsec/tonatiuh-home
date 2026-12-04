// Contrato 1.18: el TP-Link rechazó la entrada (403 al entrar). Fuentes y Salud lo dicen con el texto del núcleo, en su idioma.
import { entrar, expect, ir, test } from './base';

for (const [idioma, fuente, que, revisar] of [
  ['es', 'El TP-Link rechazó la entrada (la contraseña o el protocolo)', 'El TP-Link del estudio rechazó la entrada', 'si están bien, el aparato pide otro protocolo'],
  ['en', 'The TP-Link refused the login (password or protocol)', 'The study TP-Link refused the login', "if they're right, the device wants another protocol"],
] as const) test(`${idioma}: tplink.rechazo en Fuentes (caído) y tplink_rechazo en Salud`, async ({ page, casa }) => {
  await casa.sim({ silencio: true, tplinkFuente: 'rechazo' });
  await entrar(page, casa, 'admin', { idioma });
  await ir(page, casa, '/ajustes/fuentes');
  await expect(page.locator('tr', { hasText: idioma === 'es' ? 'TP-Link del estudio' : 'Study TP-Link' })).toContainText(fuente);
  await ir(page, casa, '/operacion');
  const h = page.locator('ul.hall li', { hasText: que });
  await expect(h).toHaveCount(1);
  await expect(h).toContainText(revisar);
});
