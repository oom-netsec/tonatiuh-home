// Dialogos (el PIN y la confirmación que comparten las vistas): el PIN nunca se guarda; uno malo lo dice y deja reintentar.
import { login, expect, go, send, test } from './base';

test('PIN: se borra al cerrar y no queda guardado; uno malo lo dice sin cerrar el diálogo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await send(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(d).toHaveCount(0);
  await send(page, 'Acciones rápidas', 'Reiniciar PoE');
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await d.getByLabel('PIN').fill('9999');
  await d.getByRole('button', { name: 'Reiniciar PoE', exact: true }).click();
  if (await d.getByLabel('Entiendo lo que se cae').count()) { await d.getByLabel('Entiendo lo que se cae').check(); await d.getByLabel('PIN').fill('9999'); await d.getByRole('button', { name: 'Reiniciar PoE', exact: true }).click(); }
  await expect(d.getByRole('alert')).toContainText('Ese PIN no es');
  await expect(d).toBeVisible();
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain('9999');
});
