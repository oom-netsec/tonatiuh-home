// Huecos de paridad (contrato 1.2). Cada prueba falló antes de su cambio.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, mandar, test, uid } from './base';

const accion = async (page: Page, puerto: RegExp, nombre: string) => {
  await page.getByRole('button', { name: puerto }).click();
  await mandar(page, nombre === 'Probar cable' ? 'Configs' : 'Acciones rápidas', nombre);
  const d = page.getByRole('dialog'), e = d.getByLabel('Entiendo lo que se cae');
  if (await e.count()) await e.check();
  await d.getByLabel('PIN').fill('1234');
  await d.getByRole('button', { name: nombre, exact: true }).click();
};

test('1. una acción que sale bien dice qué quedó', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await accion(page, /Gi0\/6:/, 'Apagar');
  await expect(page.locator('.curso .caja.hecha')).toContainText(/Apagar en Gi0\/6.*arriba → apagado/, { timeout: 10_000 });
});

test('1. la prueba de cable se lee entera y se queda hasta cerrarla', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await accion(page, /Gi0\/6:/, 'Probar cable');
  const d = page.getByRole('dialog', { name: 'Prueba de cable: Gi0/6' });
  await expect(d).toBeVisible({ timeout: 10_000 });
  await expect(d.getByRole('listitem')).toHaveText([/par 1-2 bien, largo 12 m/, /par 3-6 bien, largo 12 m/, /par 4-5 abierto, falla a 7 m/, /par 7-8 roto, falla a 3 m/]);
  await page.waitForTimeout(9000);
  await expect(d).toBeVisible();
  await d.getByRole('button', { name: 'Cerrar', exact: true }).click();
  await expect(d).toHaveCount(0);
});

test('1. en inglés, «broken» no sale con palomita: solo «good» la lleva', async ({ page, casa }) => {
  await entrar(page, casa, 'admin', { idioma: 'en' });
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/6:/ }).click();
  await mandar(page, 'Configs', 'Test cable');
  await page.getByRole('dialog').getByLabel('PIN').fill('1234');
  await page.getByRole('dialog').getByRole('button', { name: 'Test cable', exact: true }).click();
  const d = page.getByRole('dialog', { name: /Gi0\/6/ });
  await expect(d.getByRole('listitem')).toHaveText([/pair 1-2 good, length 12 m/, /pair 3-6 good, length 12 m/, /pair 4-5 open, fault at 7 m/, /pair 7-8 broken, fault at 3 m/], { timeout: 10_000 });
  const icono = (i: number) => d.getByRole('listitem').nth(i).locator('path').getAttribute('d');
  expect(await icono(0)).toBe(await icono(1));
  expect(await icono(3)).toBe(await icono(2)); // roto, como abierto: aviso
  expect(await icono(3)).not.toBe(await icono(0));
});

test('1. un puerto protegido dice qué no se puede hacer', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.getByRole('button', { name: /Gi0\/2:/ }).click();
  await expect(page.getByText(/Sin apagar, reiniciar enlace ni vlan/i)).toBeVisible();
});

test('2. retirados: se piden aparte, se ven, se reactivan y se borran', async ({ page, casa }) => {
  await entrar(page, casa);
  const pide = page.waitForRequest((r) => r.url().includes('etapa=retirado'));
  await ir(page, casa, '/equipos');
  await page.getByRole('button', { name: 'Retirados' }).click();
  await pide;
  const fila = page.locator('tbody tr', { hasText: 'Cámara anterior' });
  await expect(fila).toHaveCount(1);
  await fila.getByRole('button', { name: 'Reactivar' }).click();
  await expect(fila).toHaveCount(0);
  await ir(page, casa, `/equipos/${uid(12)}`);
  await page.getByRole('button', { name: 'Retirar' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Retirar' }).click();
  await ir(page, casa, '/equipos');
  await page.getByRole('button', { name: 'Retirados' }).click();
  await page.locator('tbody tr', { hasText: 'Televisión' }).getByRole('button', { name: 'Borrar' }).click();
  await page.getByRole('dialog').getByRole('textbox').fill('Televisión');
  await page.getByRole('dialog').getByRole('button', { name: 'Borrar para siempre' }).click();
  await expect(page.locator('tbody tr', { hasText: 'Televisión' })).toHaveCount(0);
});

test('3. la computadora: procesador y memoria de 24 h juntos, y sus dos discos', async ({ page, casa }) => {
  const claves: string[] = [];
  page.on('request', (r) => { const m = /metricas\/(pc\.[^?]+)/.exec(decodeURIComponent(r.url())); if (m) claves.push(m[1]!); });
  await entrar(page, casa);
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.locator('figcaption', { hasText: 'Procesador' })).toContainText('Memoria');
  expect(new Set(claves)).toEqual(new Set([`pc.${uid(8)}.cpu`, `pc.${uid(8)}.ram`]));
  await expect(page.locator('dl.temps', { hasText: 'Disco C:' })).toContainText('Disco E:');
  await expect(page.locator('dl.temps div', { hasText: 'Disco E:' })).toContainText('sin dato');
});

test('4. plano Wi-Fi: halo por calidad, clientes y señal de cada punto, y tocarlo filtra', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const p = page.locator('.plano-wifi');
  await expect(p.locator('.halo.buena')).toHaveCount(2); // Norte y Centro, en planta baja
  await expect(p.getByRole('button', { name: /AP Norte: \d+ clientes?, señal -52 dBm/ })).toBeVisible();
  await expect(p.getByRole('link', { name: /Impresora de tinta, en línea/i })).toBeVisible();
  await p.getByRole('button', { name: /AP Centro:/ }).click();
  await expect(page.getByRole('heading', { name: 'En AP Centro' })).toBeVisible();
  await page.getByRole('group', { name: 'Piso' }).getByRole('button', { name: 'Primer piso' }).click();
  await expect(p.locator('.halo.regular')).toHaveCount(2); // Sur y Azotea, en el primer piso
});

test('4. descartes por hora del puerto de un punto de acceso', async ({ page, casa }) => {
  await entrar(page, casa);
  const pide = page.waitForRequest((r) => decodeURIComponent(r.url()).includes('/operacion/metricas/sw.Gi0/10.descartes'));
  await ir(page, casa, '/red/wifi');
  await page.getByRole('button', { name: /^AP Centro EJ/ }).click();
  await pide;
  await expect(page.getByText('Descartes por hora de AP Centro, Gi0/10')).toBeVisible();
});

test('5. clientes: SSID, SNR y buscador', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/wifi');
  const t = page.locator('table', { hasText: 'Velocidad' });
  await expect(t.locator('th')).toContainText(['Equipo', 'Señal', 'Punto', 'Red', 'Banda']);
  await expect(t.locator('tbody tr').first()).toContainText('RedEjemplo');
  await expect(t.locator('tbody tr').first()).toContainText(/SNR \d+/);
  await page.getByPlaceholder('Nombre, IP, MAC o red').fill('ipad');
  await expect(t.locator('tbody tr')).toHaveCount(1);
});

test('5. el detalle de un cliente: señal de 24 h, su punto, sus eventos y su historia', async ({ page, casa }) => {
  await entrar(page, casa);
  const mac = '00:00:5e:00:53:18'; // iPad
  await ir(page, casa, '/red/wifi');
  const rssi = page.waitForRequest((r) => decodeURIComponent(r.url()).includes(`/metricas/wifi.${mac}.rssi?horas=24`)), ev = page.waitForRequest((r) => decodeURIComponent(r.url()).includes(`/red/eventos?`) && decodeURIComponent(r.url()).includes(`objeto=${mac}`));
  await page.getByRole('link', { name: 'Señal de iPad' }).click();
  await rssi; await ev;
  await expect(page.getByRole('heading', { level: 1, name: 'iPad' })).toBeVisible();
  await expect(page.getByText('AP Centro').first()).toBeVisible();
  await expect(page.getByRole('img', { name: /Señal: de -\d+/ })).toBeVisible();
  await expect(page.getByText(/saltó de/).first()).toBeVisible();
  await page.getByRole('button', { name: 'Ver más' }).click();
});

test('5. por aprobar y sin identificar abren la historia de la MAC', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/por-aprobar');
  const pide = page.waitForRequest((r) => decodeURIComponent(r.url()).includes('/red/expediente/00:00:5e:00:53:5a'));
  await page.getByRole('link', { name: 'Historia de 00:00:5e:00:53:5a' }).first().click();
  await pide;
  await expect(page.getByText('Primera vez')).toBeVisible();
  await ir(page, casa, '/equipos/por-aprobar');
  await expect(page.locator('li.chica').getByRole('link', { name: /Historia de/ })).toHaveCount(1);
});

test('6. alta de un grabador: canales, regla, nombre en el controlador y puerto libre', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/equipos/alta');
  await page.getByRole('button', { name: 'Seguir sin MAC' }).click();
  await page.getByLabel('Nombre').fill('DVR nuevo');
  await page.getByLabel('Tipo').selectOption('dvr');
  await page.getByRole('combobox', { name: /^Video/ }).selectOption('dahua');
  await page.getByLabel('Canales').fill('1-4, 6');
  await page.getByRole('button', { name: 'Seguir' }).click();
  const puerto = page.getByLabel('Puerto del switch');
  await expect(puerto.locator('option')).toHaveText(['Sin elegir', 'Gi0/13', 'Gi0/14', 'Gi0/15']);
  await puerto.selectOption('Gi0/13');
  await page.getByRole('button', { name: 'Seguir' }).click();
  await page.getByLabel('Regla de estado').selectOption('camaras');
  await page.getByRole('button', { name: 'Seguir' }).click();
  const alta = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/equipos')), enlace = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/red/enlaces'));
  await page.locator('.pie').getByRole('button', { name: 'Dar de alta' }).click();
  expect((await alta).postDataJSON()).toMatchObject({ flujos: [1, 2, 3, 4, 6].map((canal) => ({ tipo: 'dahua', canal, secreto: 'falta' })), rolRed: { regla: 'camaras' } });
  expect((await enlace).postDataJSON()).toMatchObject({ tipo: 'cable', b: { equipo: uid(2), puerto: 'Gi0/13' } });
  await expect(page.getByRole('heading', { level: 1, name: 'DVR nuevo' })).toBeVisible();
});

test('6. editar: video, nombre en el controlador y regla; canales mal escritos se dicen', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(3)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.getByLabel('Nombre en el controlador Wi-Fi')).toHaveValue('AP Norte');
  await d.getByLabel('Nombre en el controlador Wi-Fi').fill('Sala');
  await d.getByLabel('Regla de estado').selectOption('en_linea');
  await d.getByRole('combobox', { name: /^Video/ }).selectOption('dahua');
  await d.getByLabel('Canales').fill('1-40');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d.getByRole('alert')).toContainText('del 1 al 32');
  await d.getByLabel('Canales').fill('2');
  const p = page.waitForRequest((r) => r.method() === 'PATCH');
  await d.getByRole('button', { name: 'Guardar' }).click();
  expect((await p).postDataJSON().cambios).toMatchObject({ rolRed: { ap: 'Sala', regla: 'en_linea' }, flujos: [{ tipo: 'dahua', canal: 2 }] });
  await expect(d).toHaveCount(0);
});

test('6. editar sin tocar el video no lo manda', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(17)}`);
  const p = page.waitForRequest((r) => r.method() === 'PATCH');
  await page.getByRole('button', { name: 'Editar' }).click();
  await expect(page.getByLabel('Canales')).toHaveValue('1-4');
  await page.getByRole('dialog').getByLabel('Notas').fill('x');
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  expect(Object.keys((await p).postDataJSON().cambios)).not.toContain('flujos');
});

test('7. salud y movimientos dicen el nombre; movimientos tiene «Ver más»', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  for (const n of ['Sensor de cisterna', 'Consola', 'Cámara Azotea']) await expect(page.getByRole('heading', { name: n })).toBeVisible();
  await expect(page.locator('.hall')).not.toContainText('00:00:5e:00:53:19');
  await ir(page, casa, '/red/wifi');
  const m = page.locator('.movs li');
  await expect(m.first()).toContainText('Teléfono A');
  await expect(m).toHaveCount(40);
  await page.getByRole('button', { name: 'Ver más' }).click();
  await expect.poll(() => m.count()).toBeGreaterThan(70);
});

test('7. aviso «sin guardar» en cualquier vista', async ({ page, casa }) => {
  await page.route('**/api/v1/red/switch', async (r) => { const x = await r.fetch(); await r.fulfill({ json: { ...(await x.json()), sinGuardar: true } }); });
  await entrar(page, casa);
  for (const v of ['/', '/equipos', '/operacion/proveedor']) {
    await ir(page, casa, v);
    await expect(page.getByRole('link', { name: /El switch tiene cambios sin guardar/ })).toBeVisible();
  }
});

test('7. Tiempo: ±1 min; un incidente abre 60 s después de su inicio', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/tiempo');
  const v = () => page.getByRole('slider', { name: 'Momento' }).inputValue().then(Number);
  const a = await v();
  await page.getByRole('button', { name: '−1 min' }).click();
  await expect.poll(v).toBe(a - 60_000);
  await page.getByRole('button', { name: '+1 min' }).click();
  await expect.poll(v).toBe(a);
  await ir(page, casa, '/operacion/incidentes');
  const inc = await page.evaluate(async () => (await (await fetch('/api/v1/operacion/incidentes?dias=30')).json())[0].inicio);
  const pide = page.waitForRequest((r) => r.url().includes('/operacion/foto'));
  await page.getByRole('link', { name: 'Ver la red en ese momento' }).first().click();
  const cuando = new URL((await pide).url()).searchParams.get('cuando')!;
  expect(new Date(cuando).getTime() - new Date(inc).getTime()).toBe(60_000);
});

test('8. presencia: vista conjunta, línea a 24 h y aviso de MAC cambiada', async ({ page, casa }) => {
  await page.route('**/casa/presencia/*', (r) => r.fulfill({ json: [{ desde: new Date(Date.now() - 6 * 36e5).toISOString(), hasta: new Date().toISOString(), enCasa: true, piso: 'pb' }] }));
  await entrar(page, casa);
  await ir(page, casa, '/equipos/presencia');
  await expect(page.locator('article')).toHaveCount(3);
  await expect(page.locator('article', { hasText: 'iPad' })).toContainText('más de 24 h: ¿cambió su MAC');
  await expect(page.locator('article', { hasText: 'Teléfono A' })).not.toContainText('más de 24 h');
  const [l, t] = await page.locator('article').first().locator('.linea').evaluate((x) => { const i = x.querySelector('i')!.getBoundingClientRect(), b = x.getBoundingClientRect(); return [(i.left - b.left) / b.width, i.width / b.width]; });
  expect(l).toBeCloseTo(0.75, 1); // seis de las 24 h: el último cuarto
  expect(t).toBeCloseTo(0.25, 1);
  await ir(page, casa, `/equipos/${uid(24)}`);
  await expect(page.getByText('más de 24 h: ¿cambió su MAC')).toBeVisible();
});

test('8. pared: disponibilidad de hoy, primer problema, piso de cada quien, switch entero', async ({ page, casa }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`${casa.base}/pared#llave=secreta-123`);
  await expect(page.getByText('99.72 % hoy')).toBeVisible();
  await expect(page.getByText('Sensor de cisterna: No contesta desde hace 47 minutos')).toBeVisible();
  await expect(page.locator('li', { hasText: 'Teléfono A' })).toContainText('Primer piso');
  await expect(page.locator('dl.cifras')).toContainText('Procesador');
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(true);
});

test('8. tiempo caído en 7 días y señal promedio de la casa', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await expect(page.getByText('27 min sin internet en 7 días')).toBeVisible();
  await ir(page, casa, '/red/wifi');
  await expect(page.getByText(/Señal promedio de la casa/)).toBeVisible();
});

test('9. gráficas juntas con nombres legibles', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/metricas');
  await expect(page.getByRole('heading', { name: 'Clientes por punto de acceso' })).toBeVisible();
  await expect(page.locator('figure', { hasText: 'AP Norte' }).first()).toContainText('AP Azotea');
  await expect(page.locator('section', { has: page.getByRole('heading', { name: 'Switch: temperatura y procesador' }) }).locator('figcaption')).toContainText(/Temperatura.*Procesador/);
  await expect(page.locator('section', { has: page.getByRole('heading', { name: 'Uso del canal en AP Norte' }) }).locator('figcaption')).toContainText(/2.4 GHz.*5 GHz/);
});

test('9. direcciones: con MAC no está libre; bloque, filtro y orden', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/direcciones');
  const fila = page.locator('tbody tr', { hasText: '00:00:5e:00:53:5a' });
  await expect(fila).toContainText('Sin identificar');
  await expect(fila).not.toContainText('libre');
  await expect(page.locator('th')).toContainText(['IP', 'Equipo', 'Bloque']);
  await page.getByRole('group', { name: 'Bloque' }).getByRole('button', { name: 'Núcleo' }).click();
  await expect(page.locator('tbody tr', { hasText: 'Lavadora' })).toHaveCount(0);
  await expect(page.locator('tbody tr', { hasText: 'Servidor Tonatiuh' })).toHaveCount(1);
  await page.getByRole('group', { name: 'Bloque' }).getByRole('button', { name: 'Núcleo' }).click();
  await page.getByRole('button', { name: 'Bloque', exact: true }).click();
  await expect(page.locator('th[aria-sort="ascending"]')).toContainText('Bloque');
});

test('9. planos: un piso o la hoja completa, con equipos o sin ellos', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red/distancia');
  await page.getByRole('button', { name: 'Exportar plano' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Con los equipos').uncheck();
  const a = page.waitForRequest((r) => r.url().endsWith('/casa/planos?equipos=false&idioma=es'));
  await d.getByRole('button', { name: 'La casa en una hoja' }).click();
  await a;
  await page.getByRole('button', { name: 'Exportar plano' }).click();
  await d.getByLabel('Con los equipos').check();
  const b = page.waitForRequest((r) => r.url().endsWith('/casa/planos/pb?idioma=es'));
  await page.getByRole('dialog').getByRole('button', { name: 'Planta baja' }).click();
  await b;
});

test('10. cada icono del catálogo tiene dibujo propio y no se ofrece ninguno de más', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red');
  const cat = await page.evaluate(async () => (await (await fetch('/api/v1/equipos/catalogos')).json()).iconos as string[]);
  await page.locator(`.svelte-flow__node[data-id="${uid(17)}"]`).click();
  await expect(page.locator('.iconos button')).toHaveCount(cat.length);
  await expect(page.locator('.iconos button[aria-pressed=true]')).toHaveAttribute('aria-label', 'Grabador');
});

test('10. host: en una Raspberry se dice el voltaje; en otra máquina, nada (contrato 0.1)', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await expect(page.getByText('Buen voltaje')).toBeVisible();
  await expect(page.getByText('17.4 GB libres')).toBeVisible();
  await casa.sim({ host: { esRaspberry: false } });
  await page.reload();
  await expect(page.getByText('17.4 GB libres')).toBeVisible();
  await expect(page.getByText('Buen voltaje')).toHaveCount(0);
});
