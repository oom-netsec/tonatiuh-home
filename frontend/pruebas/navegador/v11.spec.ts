// Contrato 1.1 y correcciones de la auditoría. Cada prueba falló antes de su arreglo.
import type { Page } from '@playwright/test';
import { entrar, expect, ir, RUTAS, test, uid } from './base';

test('interfaces: cambia modo e IP esperada, agrega y quita una MAC, y valida', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(12)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modo de IP').selectOption('reserva');
  await d.getByLabel('IP esperada').fill('192.0.2.300');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d.getByRole('alert')).toContainText('IP');
  await d.getByLabel('IP esperada').fill('192.0.2.50');
  await d.getByRole('button', { name: 'Agregar interfaz' }).click();
  await d.getByLabel('MAC').last().fill('00:00:5E:00:53:AA');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByText('00:00:5e:00:53:aa')).toBeVisible();
  await expect(page.getByText('Se ve en 192.0.2.22')).toBeVisible();
  const e = await page.evaluate(async (id) => (await fetch(`/api/v1/equipos/${id}`)).json(), uid(12));
  expect(e.interfaces).toHaveLength(2);
  expect(e.interfaces[0]).toMatchObject({ mac: '00:00:5e:00:53:0c', modoIp: 'reserva', ipEsperada: '192.0.2.50' });
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /Quitar la interfaz 00:00:5e:00:53:aa/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByText('00:00:5e:00:53:aa')).toHaveCount(0);
});

test('editar sin tocar interfaces no las manda', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(12)}`);
  const pide = page.waitForRequest((r) => r.method() === 'PATCH');
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByLabel('Notas').fill('hola');
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  expect(Object.keys((await pide).postDataJSON().cambios)).not.toContain('interfaces');
});

test('quitar del plano se guarda de verdad', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`);
  await page.getByRole('button', { name: 'Mover' }).click();
  await page.getByRole('button', { name: 'Quitar del plano' }).click();
  await page.getByRole('button', { name: 'Guardar lugar' }).click();
  await expect(page.getByText('Sin lugar fijo.')).toBeVisible();
  expect(await page.evaluate(async (id) => (await (await fetch(`/api/v1/equipos/${id}`)).json()).lugar, uid(14))).toBe(null);
});

test('borrar pide el nombre exacto y lo manda en confirmo', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(27)}`);
  await page.getByRole('button', { name: 'Borrar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.getByRole('button', { name: 'Borrar para siempre' })).toBeDisabled();
  await d.getByLabel(/Escribe/).fill('cámara anterior');
  await expect(d.getByRole('button', { name: 'Borrar para siempre' })).toBeDisabled();
  await d.getByLabel(/Escribe/).fill('Cámara anterior');
  await d.getByRole('button', { name: 'Borrar para siempre' }).click();
  await expect(page).toHaveURL(/\/equipos$/);
  expect(await page.evaluate(async (id) => (await fetch(`/api/v1/equipos/${id}`)).status, uid(27))).toBe(404);
});

test('contorno de cuartos: el plano dibuja lo que manda la API, con rectángulo si no hay contorno', async ({ page, casa }) => {
  await page.route('**/api/v1/casa/pisos', (r) => r.fulfill({ json: [{ id: 'pb', titulo: 'Planta baja', alturaCm: 260, muros: [[0, 0, 100, 0]], cuartos: [{ nombre: 'Cuarto L', x: 0, y: 0, ancho: 100, fondo: 100, puntos: [[0, 0], [100, 0], [100, 50], [50, 50], [50, 100], [0, 100]] }, { nombre: 'Cuarto recto', x: 100, y: 0, ancho: 50, fondo: 80 }] }] }));
  await entrar(page, casa);
  await ir(page, casa, `/equipos/${uid(14)}`);
  await expect(page.locator('polygon[points="1600,0 1600,100 1550,100 1550,50 1500,50 1500,0"]')).toHaveCount(1);
  await expect(page.locator('polygon[points="1600,100 1600,150 1520,150 1520,100"]')).toHaveCount(1);
});

test('el evento puerto refresca el switch y el de wifi no', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.waitForTimeout(1200);
  let veces = 0;
  page.on('request', (r) => { if (r.url().endsWith('/red/switch')) veces++; });
  const ev = { cuando: new Date().toISOString(), tipo: 'puerto', objeto: 'Gi0/5', equipo: null, de: 'arriba', a: 'abajo' };
  await casa.sim({ evento: 'wifi', datos: { ...ev, tipo: 'roaming' } });
  await page.waitForTimeout(900);
  expect(veces).toBe(0);
  await casa.sim({ evento: 'puerto', datos: ev });
  await expect.poll(() => veces).toBe(1);
  await page.getByRole('link', { name: 'Wi-Fi' }).click();
  await expect(page.locator('.movs li').filter({ hasText: 'Gi0/5 pasó de arriba a abajo' })).toHaveCount(1);
});

test('una ráfaga sin pausa no deja la vista sin refrescar', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.waitForTimeout(1200);
  let veces = 0;
  page.on('request', (r) => { if (r.url().endsWith('/red/switch')) veces++; });
  const fin = Date.now() + 2500;
  while (Date.now() < fin) { await casa.sim({ evento: 'puerto', datos: { cuando: new Date().toISOString(), tipo: 'puerto', objeto: 'Gi0/5', equipo: null, de: 'a', a: 'b' } }); await page.waitForTimeout(60); }
  expect(veces).toBeGreaterThan(2);
});

test('el hallazgo lleva a su puerto', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion');
  await page.getByRole('link', { name: /Ver Gi0\/7/ }).click();
  await expect(page.getByRole('heading', { name: 'Gi0/7, Consola' })).toBeVisible();
});

test('503: se dice lo que dijo el servidor, en calma, y se puede reintentar', async ({ page, casa }) => {
  await casa.sim({ fallar: { vecinos: [503, 'sin_datos', 'Los vecinos se leen cada 15 minutos; aún no toca'], flujoCamara: [503, 'recolector', 'El video no está listo'] } });
  await entrar(page, casa);
  await ir(page, casa, '/red/vecinos');
  await expect(page.getByText('Los vecinos se leen cada 15 minutos; aún no toca')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await casa.sim({ fallar: {} });
  await page.getByRole('button', { name: 'Reintentar' }).click();
  await expect(page.getByText('Redes por canal')).toBeVisible();
  await casa.sim({ fallar: { flujoCamara: [503, 'recolector', 'El video no está listo'] } });
  await ir(page, casa, '/camaras');
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await expect(page.getByRole('dialog').getByText('El video no está listo')).toBeVisible();
  await page.route('**/api/v1/sesion', (r) => r.fulfill({ status: 503, json: { codigo: 'sin_datos', mensaje: 'Tonatiuh está arrancando', idPeticion: 'x' } }));
  await page.reload();
  await expect(page.getByText('Tonatiuh está arrancando')).toBeVisible();
});

test('401: solo sin_sesion saca; pin y credencial no, y nadie sondea', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/operacion/respaldos');
  let sondeos = 0;
  page.on('request', (r) => { if (r.url().endsWith('/api/v1/sesion') && r.method() === 'GET') sondeos++; });
  await page.getByRole('button', { name: 'Descargar' }).first().click();
  await page.getByRole('dialog').getByLabel('PIN').fill('9999');
  await page.getByRole('dialog').getByRole('button', { name: 'Descargar' }).click();
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('no es');
  await page.waitForTimeout(400);
  expect(sondeos).toBe(0);
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await page.route('**/operacion/bitacora?*', (r) => r.fulfill({ status: 401, json: { codigo: 'raro', mensaje: 'x', idPeticion: 'x' } }));
  await page.getByRole('link', { name: 'Bitácora' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible(); // código desconocido: manda su estado HTTP
  expect(sondeos).toBe(0);
});

test('cámaras: pide el flujo con Camara.id tal cual', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  const r = page.waitForResponse((x) => x.url().includes('/flujo'));
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  expect((await r).status()).toBe(200);
  expect((await r).url()).toContain('/camaras/dvr-1-k2/flujo');
});

// go2rtc de mentiras: WebRTC no existe y MSE «toca» en cuanto llega la primera parte.
async function videoFalso(page: Page, como: 'mse' | 'webrtc') {
  await page.addInitScript((modo) => {
    const w = window as any;
    w.__ws = [];
    w.__pc = [];
    w.WebSocket = class extends EventTarget {
      static OPEN = 1; readyState = 0; binaryType = ''; onopen: any; onclose: any; onmessage: any; onerror: any; url: string;
      constructor(u: URL | string) { super(); this.url = String(u); w.__ws.push(this); setTimeout(() => { this.readyState = 1; this.onopen?.({}); }, 5); }
      send(t: string) {
        const m = JSON.parse(t);
        if (m.type === 'webrtc/offer') setTimeout(() => this.onmessage?.({ data: JSON.stringify({ type: 'webrtc/answer', value: 'x' }) }), 5);
        if (m.type === 'mse') setTimeout(() => { this.onmessage?.({ data: JSON.stringify({ type: 'mse', value: 'video/mp4; codecs="avc1.640029"' }) }); this.late(); }, 5);
      }
      late() { const t = setInterval(() => { if (this.readyState !== 1 || w.__mudo) return void clearInterval(t); this.onmessage?.({ data: new ArrayBuffer(8) }); }, 300); document.querySelectorAll('video').forEach((v) => v.dispatchEvent(new Event('playing'))); }
      close() { if (this.readyState === 3) return; this.readyState = 3; }
      corta() { this.readyState = 3; this.onclose?.({}); }
    };
    w.RTCPeerConnection = modo === 'mse' ? class { constructor() { throw new Error('sin webrtc'); } } : class {
      connectionState = 'new'; localDescription = { sdp: 'x' }; ontrack: any; onicecandidate: any; onconnectionstatechange: any;
      constructor() { w.__pc.push(this); }
      addTransceiver() {} createOffer() { return Promise.resolve({}); } setLocalDescription() { return Promise.resolve(); } addIceCandidate() { return Promise.resolve(); }
      setRemoteDescription() { this.connectionState = 'connected'; setTimeout(() => document.querySelectorAll('video').forEach((v) => v.dispatchEvent(new Event('playing'))), 5); return Promise.resolve(); }
      close() { this.connectionState = 'closed'; }
      cae(e: string) { this.connectionState = e; this.onconnectionstatechange?.(); }
    };
    class MS extends EventTarget { static isTypeSupported() { return true; } constructor() { super(); setTimeout(() => this.dispatchEvent(new Event('sourceopen')), 5); } addSourceBuffer() { return Object.assign(new EventTarget(), { updating: false, buffered: { length: 0 }, appendBuffer() {}, remove() {}, mode: '' }); } }
    w.MediaSource = MS;
    w.ManagedMediaSource = undefined;
    URL.createObjectURL = () => 'blob:falso';
    let t = 0;
    Object.defineProperty(HTMLMediaElement.prototype, 'currentTime', { get: () => (w.__mudo ? t : (t += 0.1)), set: () => {} });
    Object.defineProperty(HTMLMediaElement.prototype, 'src', { set: () => {}, get: () => '' });
    HTMLMediaElement.prototype.play = () => Promise.resolve();
  }, como);
}
const enVivo = (page: Page) => page.locator('dialog video.si');
for (const [n, modo, corta] of [
  ['MSE: se cierra el socket', 'mse', () => (window as any).__ws.at(-1).corta()],
  ['MSE: deja de mandar', 'mse', () => { (window as any).__mudo = true; }],
  ['WebRTC: se pierde la conexión', 'webrtc', () => (window as any).__pc.at(-1).cae('disconnected')],
  ['WebRTC: la puerta cierra el socket a las 12 h', 'webrtc', () => (window as any).__ws.at(-1).corta()],
  ['WebRTC: falla', 'webrtc', () => (window as any).__pc.at(-1).cae('failed')],
  ['WebRTC: imagen congelada', 'webrtc', () => { (window as any).__mudo = true; }],
] as const) {
  test(`video cortado después de vivo, ${n}: lo dice, quita el cuadro y vuelve solo con permiso nuevo`, async ({ page, casa }) => {
    await videoFalso(page, modo);
    await entrar(page, casa);
    await ir(page, casa, '/camaras');
    let permisos = 0;
    page.on('request', (r) => { if (r.url().includes('/flujo')) permisos++; });
    await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
    await expect(enVivo(page)).toHaveCount(1);
    const antes = permisos;
    await page.evaluate(corta);
    await expect(page.getByRole('dialog').getByText(/Se cortó el video/)).toBeVisible({ timeout: 20_000 });
    await expect(enVivo(page)).toHaveCount(0);
    await page.evaluate(() => { (window as any).__mudo = false; });
    await expect(enVivo(page)).toHaveCount(1, { timeout: 15_000 });
    expect(permisos).toBeGreaterThan(antes);
  });
}

test('video que no vuelve: la espera entre intentos crece', async ({ page, casa }) => {
  await casa.sim({ fallar: { flujoCamara: [503, 'recolector', 'Sin video'] } });
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  const cuando: number[] = [];
  page.on('request', (r) => { if (r.url().includes('/flujo')) cuando.push(Date.now()); });
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await page.waitForTimeout(9000);
  const huecos = cuando.slice(1).map((t, i) => t - cuando[i]!).filter((h) => h > 500);
  expect(huecos.length).toBeGreaterThanOrEqual(2);
  expect(huecos.length).toBeLessThan(6);
  expect(huecos.at(-1)!).toBeGreaterThan(huecos[0]! * 1.5);
});

test('video: un 401 al volver a pedir manda a entrar y no insiste', async ({ page, casa }) => {
  await videoFalso(page, 'mse');
  await entrar(page, casa);
  await ir(page, casa, '/camaras');
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await expect(enVivo(page)).toHaveCount(1);
  let permisos = 0;
  page.on('request', (r) => { if (r.url().includes('/flujo')) permisos++; });
  await casa.sim({ cerrarSesiones: true });
  await page.evaluate(() => (window as any).__ws.at(-1).corta());
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible({ timeout: 8000 });
  await page.waitForTimeout(4000);
  expect(permisos).toBe(1);
});

test('SSE: si reconecta sin haber recibido ningún id, pide todo de nuevo', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/red/switch');
  await page.waitForTimeout(1200);
  let veces = 0;
  page.on('request', (r) => { if (r.url().endsWith('/red/switch')) veces++; });
  await casa.sim({ cortar: true });
  await expect.poll(() => veces, { timeout: 6000 }).toBe(1);
});

test('SSE: con «todo» se olvida lo que llegó en vivo, no se queda pegado', async ({ page, casa }) => {
  await casa.sim({ silencio: true });
  await entrar(page, casa);
  await ir(page, casa, '/');
  await page.waitForTimeout(800);
  await casa.sim({ evento: 'estado', datos: { equipo: uid(12), estado: 'caido', desde: new Date().toISOString() } });
  await expect(page.getByRole('button', { name: 'Televisión, caído' })).toBeVisible();
  await casa.sim({ evento: 'inventario', datos: { objeto: 'todo', id: '', revision: 0 } });
  await expect(page.getByRole('button', { name: 'Televisión, en línea' })).toBeVisible();
});

for (const rol of ['lector', 'pared'] as const) {
  test(`comparar: a ${rol} no se le ofrece ahora ni arranque, y una liga vieja no los pide`, async ({ page, casa }) => {
    if (rol === 'lector') await entrar(page, casa, 'lector');
    else { await page.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1')); await page.goto(`${casa.base}/pared`); await page.evaluate(() => fetch('/api/v1/sesion/pared', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"llave":"ok"}' })); }
    const pedidas: string[] = [];
    page.on('request', (r) => { if (r.url().includes('/comparar')) pedidas.push(r.url()); });
    await ir(page, casa, '/operacion/respaldos');
    const op = await page.getByLabel('Primera configuración').first().locator('option').allInnerTexts();
    expect(op.length).toBeGreaterThan(1);
    expect(op.join()).not.toMatch(/corre ahora|arranque/);
    await page.getByRole('button', { name: 'Comparar', exact: true }).first().click();
    await expect(page.locator('.comp .cuenta')).toContainText('cambiada');
    await ir(page, casa, '/operacion/respaldos?equipo=switch&a=20261122-120004&b=ahora');
    await expect(page.getByText(/solo de quien administra/)).toBeVisible();
    expect(pedidas.filter((u) => /ahora|arranque/.test(u.split('?')[1] ?? ''))).toEqual([]);
  });
}

test('editor: ni el panel ni los mandos tapan tarjetas', async ({ page, casa }) => {
  for (const [w, h] of [[1920, 1080], [1366, 1024], [834, 1194]] as const) {
    await page.setViewportSize({ width: w, height: h });
    await entrar(page, casa);
    await ir(page, casa, '/red');
    await page.locator('.svelte-flow__node-equipo').first().waitFor();
    await page.waitForTimeout(700);
    await page.locator(`.svelte-flow__node[data-id="${uid(6)}"]`).click();
    await page.waitForTimeout(500);
    const tapa = () => page.evaluate(() => {
      const encima = [...document.querySelectorAll('.editor aside, .editor .mandos > *')].map((e) => e.getBoundingClientRect());
      return [...document.querySelectorAll('.svelte-flow__node-equipo')].filter((n) => { const b = n.getBoundingClientRect(), z = document.querySelector('.lienzo')!.getBoundingClientRect(); if (b.right < z.left || b.left > z.right || b.bottom < z.top || b.top > z.bottom) return true; return encima.some((p) => Math.min(b.right, p.right) - Math.max(b.left, p.left) > 1 && Math.min(b.bottom, p.bottom) - Math.max(b.top, p.top) > 1); }).length;
    });
    expect(await tapa(), `${w}×${h} con algo elegido`).toBe(0);
    await page.getByRole('button', { name: /^Poner/ }).click();
    await page.waitForTimeout(500);
    expect(await tapa(), `${w}×${h} con el cajón`).toBe(0);
  }
});

test('editor: ninguna línea cruza una tarjeta, al abrir y al acomodar', async ({ page, casa }) => {
  await entrar(page, casa);
  await ir(page, casa, '/red');
  await page.locator('.svelte-flow__node-equipo').first().waitFor();
  await page.waitForTimeout(700);
  const cruces = () => page.evaluate(() => {
    const ns = [...document.querySelectorAll<HTMLElement>('.svelte-flow__node-equipo')].map((n) => ({ id: n.dataset.id!, b: n.getBoundingClientRect() }));
    return [...document.querySelectorAll<SVGPathElement>('path.svelte-flow__edge-path')].flatMap((p) => {
      const m = p.getScreenCTM()!, L = p.getTotalLength(), malas = new Set<string>();
      for (let d = 0; d <= L; d += 3) { const q = p.getPointAtLength(d).matrixTransform(m); for (const n of ns) if (q.x > n.b.left + 2 && q.x < n.b.right - 2 && q.y > n.b.top + 2 && q.y < n.b.bottom - 2) malas.add(n.id); }
      return [...malas].map((x) => `${p.id || p.closest('[data-id]')?.getAttribute('data-id')} cruza ${x}`);
    });
  });
  expect(await cruces()).toEqual([]);
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.waitForTimeout(1800);
  expect(await cruces()).toEqual([]);
});

test('nada cortado con puntos suspensivos se queda sin título accesible', async ({ page, casa }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1194, height: 834 });
  await entrar(page, casa);
  const mal: string[] = [];
  for (const r of RUTAS) {
    await ir(page, casa, r);
    await page.waitForTimeout(450);
    mal.push(...(await page.evaluate((ruta) => [...document.querySelectorAll<HTMLElement>('body *')].filter((e) => { const c = getComputedStyle(e); return (c.textOverflow === 'ellipsis' || c.webkitLineClamp !== 'none') && (e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 2) && e.clientWidth > 0 && e.tagName !== 'INPUT' && !e.closest('[title]'); }).map((e) => `${ruta}: «${e.textContent?.trim()}»`), r)));
  }
  expect(mal).toEqual([]);
});

test('pared: si se pierde la sesión, espera y vuelve sola; nunca enseña un formulario sin que lo pidan', async ({ page, casa }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`${casa.base}/pared#llave=secreta-123`);
  await expect(page.getByText('En casa')).toBeVisible();
  await casa.sim({ cerrarSesiones: true, cortar: true });
  await expect(page.getByText('En casa')).toBeVisible({ timeout: 25_000 }); // la llave sigue en memoria: entra de nuevo
  await expect(page.locator('input')).toHaveCount(0);
  // Recargada ya no tiene la llave: espera sin formulario y, si la sesión vuelve, sigue sola.
  await casa.sim({ cerrarSesiones: true });
  await page.reload();
  await expect(page.getByText(/Se reintenta sola/)).toBeVisible();
  await expect(page.locator('input')).toHaveCount(0);
  await page.evaluate(() => fetch('/api/v1/sesion/pared', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"llave":"otra"}' }));
  await expect(page.getByText('En casa')).toBeVisible({ timeout: 25_000 });
  // Llave revocada: no la martilla.
  await casa.sim({ cerrarSesiones: true });
  await page.reload();
  let intentos = 0;
  page.on('request', (r) => { if (r.url().endsWith('/sesion/pared')) intentos++; });
  await page.goto('about:blank');
  await page.goto(`${casa.base}/pared#llave=mala-9`);
  await page.waitForTimeout(9000);
  expect(intentos).toBe(1);
});

test('pared 24/7: miles de eventos y muchos cortes, memoria estable', async ({ page, casa }) => {
  const veces = Number(process.env.LARGA ?? 1); // LARGA=8: unos 5 minutos seguidos
  test.setTimeout(200_000 + veces * 60_000);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`${casa.base}/pared#llave=ok`);
  await expect(page.getByText('En casa')).toBeVisible();
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Performance.enable');
  const mide = async () => {
    for (let i = 0; i < 3; i++) { await cdp.send('HeapProfiler.collectGarbage'); await page.waitForTimeout(150); }
    const m = Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((x) => [x.name, x.value]));
    return { mb: m.JSHeapUsedSize! / 1048576, nodos: m.Nodes!, oyentes: m.JSEventListeners! };
  };
  const tanda = async (n: number) => { for (let i = 0; i < n; i++) { await casa.sim({ rafaga: 60 }); await page.waitForTimeout(90); if (i % 4 === 3) { await casa.sim({ cortar: true }); await page.waitForTimeout(1150); } } await page.waitForTimeout(6500); };
  await tanda(12);
  const a = await mide();
  await tanda(80 * veces);
  const b = await mide();
  console.log(`pared: ${JSON.stringify(a)} → ${JSON.stringify(b)} tras ${4800 * veces} eventos y ${20 * veces} cortes`);
  expect(b.mb - a.mb).toBeLessThan(1.2);
  expect(b.nodos - a.nodos).toBeLessThan(120);
  expect(b.oyentes - a.oyentes).toBeLessThan(20);
  expect((await casa.sim({})).oyentes).toBe(1);
  await expect(page.getByText('En casa')).toBeVisible();
});
