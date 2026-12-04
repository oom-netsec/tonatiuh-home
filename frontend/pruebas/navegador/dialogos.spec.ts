// Dialogos (el PIN y la confirmación que comparten las vistas): el PIN nunca se guarda; uno malo lo dice y deja reintentar.
import { entrar, expect, ir, mandar, test } from './base';

test('PIN: se borra al cerrar y no queda guardado; uno malo lo dice sin cerrar el diálogo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/10:/ }).click();
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  const d = page.getByRole('dialog');
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: 'Cancelar' }).click();
  await expect(d).toHaveCount(0);
  await mandar(page, 'Acciones rápidas', 'Reiniciar PoE');
  await expect(d.getByLabel('PIN')).toHaveValue('');
  await d.getByLabel('PIN').fill('9999');
  await d.getByRole('button', { name: 'Reiniciar PoE', exact: true }).click();
  if (await d.getByLabel('Entiendo lo que se cae').count()) { await d.getByLabel('Entiendo lo que se cae').check(); await d.getByLabel('PIN').fill('9999'); await d.getByRole('button', { name: 'Reiniciar PoE', exact: true }).click(); }
  await expect(d.getByRole('alert')).toContainText('Ese PIN no es');
  await expect(d).toBeVisible();
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain('9999');
});
