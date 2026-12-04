// La impresora 3D contra la nube de mentira: MQTT con TLS, API de tareas e imágenes. Los servicios son los de verdad.
import { expect, hasta, ir, test } from './base';

const ahora = (casa: any) => casa.pedir('lector', 'GET', '/equipos/bambu');
const enPantalla = (page: any) => page.locator('section.bambu');

test('todo lo que dice la impresora, en vivo y en español', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/equipos/aparatos');
  const s = enPantalla(page);
  await expect(s.getByRole('heading', { name: 'Pieza de ejemplo' })).toBeVisible();
  await expect(s).toContainText('capa 84 de 200');
  await expect(s).toContainText('Imprimiendo');
  await expect(s).toContainText('PETG');
  await expect(s).toContainText('bandeja 2, en uso');
  for (const [g, t] of [['PAUSE', 'En pausa'], ['FINISH', 'Terminada'], ['FAILED', 'Falló'], ['IDLE', 'En espera'], ['PREPARE', 'Preparando'], ['SLICING', 'Laminando'], ['INIT', 'Iniciando'], ['RARO', 'Desconocido'], ['RUNNING', 'Imprimiendo']]) {
    const n = espia.respuestas.length;
    await page.waitForTimeout(2100); // el recolector entrega un cambio de estado al instante, a lo más uno cada 2 s
    await casa.mando('/bambu', { gcode_state: g });
    await expect(s, g).toContainText(t!, { timeout: 4000 }); // por el evento: nadie recargó
    expect(espia.respuestas.length).toBe(n);
  }
  await casa.mando('/bambu', { print_error: 0x0300400c, hms: [{ attr: 0x07002000, code: 0x00020001 }] });
  await expect(s).toContainText('Error 0300-400C', { timeout: 20_000 });
  await expect(s).toContainText('Aviso HMS_0700_2000_0002_0001');
  await casa.mando('/bambu', { print_error: 0, hms: [] });
  await expect(s).not.toContainText('Error 0300', { timeout: 20_000 });
  expect(espia.quejas).toEqual([]);
});

test('portada: se ve, y al cambiar de pieza cambia sin recargar', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/equipos/aparatos');
  const lado = () => page.locator('img.portada').evaluate((x: HTMLImageElement) => x.naturalWidth).catch(() => 0);
  await expect.poll(lado).toBe(64);
  await casa.mando('/bambu', { task_id: '222', subtask_name: 'Otra pieza', gcode_state: 'PREPARE' });
  await expect(page.getByRole('heading', { name: 'Otra pieza' })).toBeVisible({ timeout: 20_000 });
  await expect.poll(lado, { timeout: 10_000 }).toBe(96);
  // una tarea sin imagen en la nube: 404, y en su lugar no queda la anterior ni una imagen rota
  await casa.mando('/bambu', { task_id: '333', subtask_name: 'Sin imagen', gcode_state: 'RUNNING' });
  await expect(page.getByRole('heading', { name: 'Sin imagen' })).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('img.portada')).toHaveCount(0);
  // y la siguiente sí tiene: vuelve a verse
  await casa.mando('/bambu', { task_id: '111', subtask_name: 'Pieza de ejemplo', gcode_state: 'PAUSE' });
  await expect.poll(lado, { timeout: 20_000 }).toBe(64);
  // impresión local: sin portada
  await page.waitForTimeout(2100);
  await casa.mando('/bambu', { task_id: '0', subtask_name: 'Local', gcode_state: 'RUNNING' });
  await expect(page.getByRole('heading', { name: 'Local' })).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('img.portada')).toHaveCount(0);
  await casa.mando('/bambu', { task_id: '111', subtask_name: 'Pieza de ejemplo', gcode_state: 'PREPARE' });
  expect(espia.quejas).toEqual([]);
});

test('luz: solo admin; prende, y 409 y 503 con su mensaje', async ({ page, casa, browser, espia }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/aparatos');
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.locator('.curso .caja.hecha', { hasText: 'encendida' })).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole('button', { name: 'Apagar la luz' })).toBeVisible();
  const c = await browser.newContext();
  await casa.sesion(c, 'lector');
  const p = await c.newPage();
  await ir(p, casa, '/equipos/aparatos');
  await expect(p.getByText('Luz encendida', { exact: true })).toBeVisible({ timeout: 7000 });
  await expect(p.getByRole('button', { name: /la luz/ })).toHaveCount(0);
  await casa.mando('/luz/niega');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(page.locator('.curso .caja.fallo', { hasText: 'la impresora no aceptó el cambio de luz' })).toBeVisible({ timeout: 15_000 });
  await casa.mando('/luz/muda');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(page.locator('.curso .caja.fallo', { hasText: 'El equipo no contesta' })).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole('button', { name: 'Apagar la luz' })).toBeVisible(); // sigue como estaba
  await casa.mando('/luz/si');
  await page.getByRole('button', { name: 'Apagar la luz' }).click();
  await expect(p.getByText('Luz apagada', { exact: true })).toBeVisible({ timeout: 7000 }); // el lector se entera por el evento
  await c.close();
  expect(espia.respuestas.map((x) => x.estado)).toEqual([409, 503]);
  expect(espia.quejas).toEqual([]);
});

test('apagada: lo dice, y la luz contesta 409 con su mensaje', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/aparatos');
  await casa.mando('/evento/disconnected');
  await expect(enPantalla(page)).toContainText('desconectada', { timeout: 30_000 });
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.getByText('La impresora 3D está desconectada')).toBeVisible();
  await casa.mando('/bambu', { gcode_state: 'RUNNING' });
  await expect(enPantalla(page)).not.toContainText('desconectada', { timeout: 30_000 });
});

test('luz sin configurar en el ejecutor: 503 con su mensaje', async ({ page, casa }) => {
  casa.configurar({ recolector: true, ejecutor: false });
  await casa.parar('ejecutor');
  casa.lanzar('ejecutor');
  await casa.sesion(page.context(), 'admin');
  await ir(page, casa, '/equipos/aparatos');
  await page.getByRole('button', { name: 'Encender la luz' }).click();
  await expect(page.locator('.curso .caja.fallo', { hasText: 'La impresora 3D no está configurada en el ejecutor' })).toBeVisible({ timeout: 15_000 });
  casa.configurar();
  await casa.parar('ejecutor');
  casa.lanzar('ejecutor');
});

test('«Vuelve a vincular la impresora»: sale sola, con lo último que se leyó, y en Fuentes', async ({ page, casa, browser }) => {
  const c = await browser.newContext();
  await casa.sesion(c, 'lector');
  const p = await c.newPage();
  await ir(p, casa, '/ajustes/fuentes');
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/equipos/aparatos');
  await casa.mando('/identidad/mala');
  await casa.parar('recolector');
  casa.lanzar('recolector');
  await hasta('que la API lo diga', async () => (await ahora(casa)).errores.some((x: string) => x.startsWith('Vuelve a vincular')), 60_000);
  await expect(enPantalla(page)).toContainText('Vuelve a vincular la impresora', { timeout: 5000 }); // sin recargar
  await expect(enPantalla(page)).toContainText('Pieza de ejemplo');
  await expect(p.locator('tr', { hasText: 'Impresora 3D' })).toContainText('Vuelve a vincular la impresora');
  await c.close();
  // el núcleo recién arrancado no tiene nada que enseñar: 503 con el mismo aviso
  await casa.parar('nucleo');
  casa.lanzar('nucleo');
  await hasta('el aviso otra vez', async () => { try { await ahora(casa); return false; } catch (x) { return String(x).includes('503') && String(x).includes('Vuelve a vincular'); } }, 90_000);
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.getByRole('status').filter({ hasText: 'Vuelve a vincular la impresora' })).toBeVisible();
  // vuelve a vincularse: reiniciar el recolector con otro token basta
  await casa.mando('/identidad/buena');
  await casa.parar('recolector');
  casa.lanzar('recolector');
  await hasta('que vuelva', async () => (await ahora(casa)).enLinea, 60_000);
  await expect(enPantalla(page)).toContainText('Pieza de ejemplo', { timeout: 10_000 }); // sola, sin recargar
});

test('la nube corta y al volver rechaza el token: también sale sola', async ({ page, casa }) => {
  try {
    await hasta('la impresora', async () => (await ahora(casa)).enLinea);
    await casa.sesion(page.context(), 'lector');
    await ir(page, casa, '/equipos/aparatos');
    await casa.mando('/identidad/mala');
    await hasta('que la API lo diga', async () => (await ahora(casa)).errores.some((x: string) => x.startsWith('Vuelve a vincular')), 60_000);
    await expect(enPantalla(page)).toContainText('Vuelve a vincular la impresora', { timeout: 5000 });
  } finally {
    await casa.mando('/identidad/buena');
    await casa.parar('recolector');
    casa.lanzar('recolector');
  }
});

test('sin configurar: lo dice en calma y las demás lecturas siguen', async ({ page, casa }) => {
  casa.configurar({ recolector: false, ejecutor: false });
  await casa.parar('recolector');
  await casa.parar('nucleo');
  casa.lanzar('nucleo');
  casa.lanzar('recolector');
  await hasta('el núcleo', async () => { try { await ahora(casa); } catch (x) { return String(x).includes('503'); } });
  await hasta('la de tinta', () => casa.pedir('lector', 'GET', '/equipos/impresora'));
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/equipos/aparatos');
  await expect(page.getByRole('status').filter({ hasText: 'de la impresora 3D' })).toBeVisible();
  await expect(page.getByText('magenta')).toBeVisible();
  // y sin el equipo en el inventario
  const id = (await casa.pedir('admin', 'GET', '/equipos')).datos.find((e: any) => e.tipo === 'impresora3d').id;
  await casa.pedir('admin', 'POST', `/equipos/${id}/retiro`);
  await page.reload();
  await expect(page.getByText('No hay impresora 3D en el inventario')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
  await casa.pedir('admin', 'DELETE', `/equipos/${id}/retiro`);
  casa.configurar();
  await casa.parar('recolector');
  casa.lanzar('recolector');
  await hasta('que vuelva', async () => (await ahora(casa)).enLinea, 60_000);
});
