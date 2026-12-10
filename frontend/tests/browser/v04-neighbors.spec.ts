// 0.4: a port's neighbor says how it was learned: CDP (cisco-ios) or LLDP (a generic switch read over SNMP).
import { login, expect, go, test } from './base';

test('el vecino de un puerto dice si llegó por CDP o por LLDP; sin plataforma, no se inventa', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network/switch?port=Gi0%2F9');
  const d = page.locator('dt', { hasText: /^Vecino/ });
  await expect(d).toHaveText('Vecino (CDP)');
  await expect(d.locator('xpath=following-sibling::dd[1]')).toContainText('EJ-AP1800');
  await page.route('**/api/v1/network/switch', async (r) => { const x = await (await r.fetch()).json(); await r.fulfill({ json: { ...x, ports: x.ports.map((p: any) => (p.neighbor ? { ...p, neighbor: { via: 'lldp', name: 'core-sw', port: 'ge-0/0/1', platform: '' } } : p)) } }); });
  await page.reload();
  await expect(d).toHaveText('Vecino (LLDP)');
  await expect(d.locator('xpath=following-sibling::dd[1]')).toHaveText('core-sw, ge-0/0/1');
});
