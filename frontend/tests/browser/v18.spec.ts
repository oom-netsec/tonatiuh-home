// Contract 1.18: the TP-Link rejected the login (403 on login). Sources and Health say so with the core's text, in their language.
import { login, expect, go, test } from './base';

for (const [language, source, what, review] of [
  ['es', 'El TP-Link rechazó la entrada (la contraseña o el protocolo)', 'El TP-Link rechazó la entrada (la contraseña o el protocolo)', 'si están bien, el aparato pide otro protocolo'],
  ['en', 'The TP-Link refused the login (password or protocol)', 'The TP-Link refused the login (password or protocol)', "if they're right, the device wants another protocol"],
] as const) test(`${language}: tplink.rechazo en Fuentes (caído) y tplink_rechazo en Salud`, async ({ page, home }) => {
  await home.sim({ silence: true, tplinkSource: 'rejection' });
  await login(page, home, 'admin', { language });
  await go(page, home, '/settings/sources');
  await expect(page.locator('tr', { hasText: 'TP-Link' })).toContainText(source);
  await go(page, home, '/operations');
  const h = page.locator('ul.hall li', { hasText: what });
  await expect(h).toHaveCount(1);
  await expect(h).toContainText(review);
});
