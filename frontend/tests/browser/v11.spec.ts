// Contract 1.1 and audit fixes. Each test failed before its fix.
import type { Page } from '@playwright/test';
import { login, expect, go, ROUTES, test, uid } from './base';

test('interfaces: cambia modo e IP esperada, agrega y quita una MAC, y valida', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(12)}`);
  await page.getByRole('button', { name: 'Editar' }).click();
  const d = page.getByRole('dialog');
  await d.getByLabel('Modo de IP').selectOption('reservation');
  await d.getByLabel('IP esperada').fill('192.0.2.300');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(d.getByRole('alert')).toContainText('IP');
  await d.getByLabel('IP esperada').fill('192.0.2.50');
  await d.getByRole('button', { name: 'Agregar interfaz' }).click();
  await d.getByLabel('MAC').last().fill('00:00:5E:00:53:AA');
  await d.getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByText('00:00:5e:00:53:aa')).toBeVisible();
  await expect(page.getByText('Se ve en 192.0.2.22')).toBeVisible();
  const e = await page.evaluate(async (id) => (await fetch(`/api/v1/devices/${id}`)).json(), uid(12));
  expect(e.interfaces).toHaveLength(2);
  expect(e.interfaces[0]).toMatchObject({ mac: '00:00:5e:00:53:0c', ipMode: 'reservation', expectedIp: '192.0.2.50' });
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /Quitar la interfaz 00:00:5e:00:53:aa/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await expect(page.getByText('00:00:5e:00:53:aa')).toHaveCount(0);
});

test('editar sin tocar interfaces no las manda', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(12)}`);
  const asks = page.waitForRequest((r) => r.method() === 'PATCH');
  await page.getByRole('button', { name: 'Editar' }).click();
  await page.getByRole('dialog').getByLabel('Notas').fill('hello');
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  expect(Object.keys((await asks).postDataJSON().changes)).not.toContain('interfaces');
});

test('quitar del plano se guarda de verdad', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(14)}`);
  await page.getByRole('button', { name: 'Mover' }).click();
  await page.getByRole('button', { name: 'Quitar del plano' }).click();
  await page.getByRole('button', { name: 'Guardar lugar' }).click();
  await expect(page.getByText('Sin lugar fijo.')).toBeVisible();
  expect(await page.evaluate(async (id) => (await (await fetch(`/api/v1/devices/${id}`)).json()).location, uid(14))).toBe(null);
});

test('borrar pide el nombre exacto y lo manda en confirmo', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, `/devices/${uid(27)}`);
  await page.getByRole('button', { name: 'Borrar' }).click();
  const d = page.getByRole('dialog');
  await expect(d.getByRole('button', { name: 'Borrar para siempre' })).toBeDisabled();
  await d.getByLabel(/Escribe/).fill('cámara anterior');
  await expect(d.getByRole('button', { name: 'Borrar para siempre' })).toBeDisabled();
  await d.getByLabel(/Escribe/).fill('Cámara anterior');
  await d.getByRole('button', { name: 'Borrar para siempre' }).click();
  await expect(page).toHaveURL(/\/devices$/);
  expect(await page.evaluate(async (id) => (await fetch(`/api/v1/devices/${id}`)).status, uid(27))).toBe(404);
});

test('contorno de cuartos: el plano dibuja lo que manda la API, con rectángulo si no hay contorno', async ({ page, home }) => {
  await page.route('**/api/v1/home/floors', (r) => r.fulfill({ json: [{ id: 'pb', title: 'Planta baja', heightCm: 260, wallSegments: [[0, 0, 100, 0]], rooms: [{ name: 'Cuarto L', x: 0, y: 0, width: 100, depth: 100, points: [[0, 0], [100, 0], [100, 50], [50, 50], [50, 100], [0, 100]] }, { name: 'Cuarto recto', x: 100, y: 0, width: 50, depth: 80 }] }] }));
  await login(page, home);
  await go(page, home, `/devices/${uid(14)}`);
  await expect(page.locator('polygon[points="1000,0 1000,100 950,100 950,50 900,50 900,0"]')).toHaveCount(1);
  await expect(page.locator('polygon[points="1000,100 1000,150 920,150 920,100"]')).toHaveCount(1);
});

test('el evento puerto refresca el switch y el de wifi no', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.waitForTimeout(1200);
  let times = 0;
  page.on('request', (r) => { if (r.url().endsWith('/network/switch')) times++; });
  const ev = { when: new Date().toISOString(), type: 'port', object: 'Gi0/5', device: null, from: 'up', to: 'down' };
  await home.sim({ event: 'wifi', data: { ...ev, type: 'roaming' } });
  await page.waitForTimeout(900);
  expect(times).toBe(0);
  await home.sim({ event: 'port', data: ev });
  await expect.poll(() => times).toBe(1);
  await page.getByRole('link', { name: 'Wi-Fi' }).click();
  await expect(page.locator('.moves li').filter({ hasText: 'Gi0/5 pasó de arriba a abajo' })).toHaveCount(1);
});

test('una ráfaga sin pausa no deja la vista sin refrescar', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.waitForTimeout(1200);
  let times = 0;
  page.on('request', (r) => { if (r.url().endsWith('/network/switch')) times++; });
  const end = Date.now() + 2500;
  while (Date.now() < end) { await home.sim({ event: 'port', data: { when: new Date().toISOString(), type: 'port', object: 'Gi0/5', device: null, from: 'a', to: 'b' } }); await page.waitForTimeout(60); }
  expect(times).toBeGreaterThan(2);
});

test('el hallazgo lleva a su puerto', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations');
  await page.getByRole('link', { name: /Ver Gi0\/7/ }).click();
  await expect(page.getByRole('heading', { name: 'Gi0/7, Consola' })).toBeVisible();
});

test('503: se dice lo que dijo el servidor, en calma, y se puede reintentar', async ({ page, home }) => {
  await home.sim({ fail: { neighbors: [503, 'no_data', 'Los vecinos se leen cada 15 minutos; aún no toca'], cameraStream: [503, 'collector', 'El video no está listo'] } });
  await login(page, home);
  await go(page, home, '/network/neighbors');
  await expect(page.getByText('Los vecinos se leen cada 15 minutos; aún no toca')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await home.sim({ fail: {} });
  await page.getByRole('button', { name: 'Reintentar' }).click();
  await expect(page.getByText('Redes por canal')).toBeVisible();
  await home.sim({ fail: { cameraStream: [503, 'collector', 'El video no está listo'] } });
  await go(page, home, '/cameras');
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await expect(page.getByRole('dialog').getByText('El video no está listo')).toBeVisible();
  await page.route('**/api/v1/session', (r) => r.fulfill({ status: 503, json: { code: 'no_data', message: 'Tonatiuh está arrancando', requestId: 'x' } }));
  await page.reload();
  await expect(page.getByText('Tonatiuh está arrancando')).toBeVisible();
});

test('401: solo sin_sesion saca; pin y credencial no, y nadie sondea', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/operations/backups');
  let polls = 0;
  page.on('request', (r) => { if (r.url().endsWith('/api/v1/session') && r.method() === 'GET') polls++; });
  await page.getByRole('button', { name: 'Descargar' }).first().click();
  await page.getByRole('dialog').getByLabel('PIN').fill('9999');
  await page.getByRole('dialog').getByRole('button', { name: 'Descargar' }).click();
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('no es');
  await page.waitForTimeout(400);
  expect(polls).toBe(0);
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await page.route('**/operations/auditLog?*', (r) => r.fulfill({ status: 401, json: { code: 'odd', message: 'x', requestId: 'x' } }));
  await page.getByRole('link', { name: 'Bitácora' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible(); // unknown code: it sends its HTTP status
  expect(polls).toBe(0);
});

test('cámaras: pide el flujo con Camara.id tal cual', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/cameras');
  const r = page.waitForResponse((x) => x.url().includes('/stream'));
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  expect((await r).status()).toBe(200);
  expect((await r).url()).toContain('/cameras/dvr-1-k2/stream');
});

// Fake go2rtc: WebRTC does not exist and MSE «plays» as soon as the first part arrives.
async function falseVideo(page: Page, how: 'mse' | 'webrtc') {
  await page.addInitScript((mode) => {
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
      late() { const t = setInterval(() => { if (this.readyState !== 1 || w.muted) return void clearInterval(t); this.onmessage?.({ data: new ArrayBuffer(8) }); }, 300); document.querySelectorAll('video').forEach((v) => v.dispatchEvent(new Event('playing'))); }
      close() { if (this.readyState === 3) return; this.readyState = 3; }
      cuts() { this.readyState = 3; this.onclose?.({}); }
    };
    w.RTCPeerConnection = mode === 'mse' ? class { constructor() { throw new Error('sin webrtc'); } } : class {
      connectionState = 'new'; localDescription = { sdp: 'x' }; ontrack: any; onicecandidate: any; onconnectionstatechange: any;
      constructor() { w.__pc.push(this); }
      addTransceiver() {} createOffer() { return Promise.resolve({}); } setLocalDescription() { return Promise.resolve(); } addIceCandidate() { return Promise.resolve(); }
      setRemoteDescription() { this.connectionState = 'connected'; setTimeout(() => document.querySelectorAll('video').forEach((v) => v.dispatchEvent(new Event('playing'))), 5); return Promise.resolve(); }
      close() { this.connectionState = 'closed'; }
      falls(e: string) { this.connectionState = e; this.onconnectionstatechange?.(); }
    };
    class MS extends EventTarget { static isTypeSupported() { return true; } constructor() { super(); setTimeout(() => this.dispatchEvent(new Event('sourceopen')), 5); } addSourceBuffer() { return Object.assign(new EventTarget(), { updating: false, buffered: { length: 0 }, appendBuffer() {}, remove() {}, mode: '' }); } }
    w.MediaSource = MS;
    w.ManagedMediaSource = undefined;
    URL.createObjectURL = () => 'blob:falso';
    let t = 0;
    Object.defineProperty(HTMLMediaElement.prototype, 'currentTime', { get: () => (w.muted ? t : (t += 0.1)), set: () => {} });
    Object.defineProperty(HTMLMediaElement.prototype, 'src', { set: () => {}, get: () => '' });
    HTMLMediaElement.prototype.play = () => Promise.resolve();
  }, how);
}
const live = (page: Page) => page.locator('dialog video.yes');
for (const [n, mode, cuts] of [
  ['MSE: se cierra el socket', 'mse', () => (window as any).__ws.at(-1).cuts()],
  ['MSE: deja de mandar', 'mse', () => { (window as any).muted = true; }],
  ['WebRTC: se pierde la conexión', 'webrtc', () => (window as any).__pc.at(-1).falls('disconnected')],
  ['WebRTC: la puerta cierra el socket a las 12 h', 'webrtc', () => (window as any).__ws.at(-1).cuts()],
  ['WebRTC: falla', 'webrtc', () => (window as any).__pc.at(-1).falls('failed')],
  ['WebRTC: imagen congelada', 'webrtc', () => { (window as any).muted = true; }],
] as const) {
  test(`video cortado después de vivo, ${n}: lo dice, quita el cuadro y vuelve solo con permiso nuevo`, async ({ page, home }) => {
    await falseVideo(page, mode);
    await login(page, home);
    await go(page, home, '/cameras');
    let permissions = 0;
    page.on('request', (r) => { if (r.url().includes('/stream')) permissions++; });
    await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
    await expect(live(page)).toHaveCount(1);
    const before = permissions;
    await page.evaluate(cuts);
    await expect(page.getByRole('dialog').getByText(/Se cortó el video/)).toBeVisible({ timeout: 20_000 });
    await expect(live(page)).toHaveCount(0);
    await page.evaluate(() => { (window as any).muted = false; });
    await expect(live(page)).toHaveCount(1, { timeout: 15_000 });
    expect(permissions).toBeGreaterThan(before);
  });
}

test('video que no vuelve: la espera entre intentos crece', async ({ page, home }) => {
  await home.sim({ fail: { cameraStream: [503, 'collector', 'Sin video'] } });
  await login(page, home);
  await go(page, home, '/cameras');
  const when: number[] = [];
  page.on('request', (r) => { if (r.url().includes('/stream')) when.push(Date.now()); });
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await page.waitForTimeout(9000);
  const gaps = when.slice(1).map((t, i) => t - when[i]!).filter((h) => h > 500);
  expect(gaps.length).toBeGreaterThanOrEqual(2);
  expect(gaps.length).toBeLessThan(6);
  expect(gaps.at(-1)!).toBeGreaterThan(gaps[0]! * 1.5);
});

test('video: un 401 al volver a pedir manda a entrar y no insiste', async ({ page, home }) => {
  await falseVideo(page, 'mse');
  await login(page, home);
  await go(page, home, '/cameras');
  await page.getByRole('button', { name: 'Ver Patio en grande' }).click();
  await expect(live(page)).toHaveCount(1);
  let permissions = 0;
  page.on('request', (r) => { if (r.url().includes('/stream')) permissions++; });
  await home.sim({ closeSessions: true });
  await page.evaluate(() => (window as any).__ws.at(-1).cuts());
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible({ timeout: 8000 });
  await page.waitForTimeout(4000);
  expect(permissions).toBe(1);
});

test('SSE: si reconecta sin haber recibido ningún id, pide todo de nuevo', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/network/switch');
  await page.waitForTimeout(1200);
  let times = 0;
  page.on('request', (r) => { if (r.url().endsWith('/network/switch')) times++; });
  await home.sim({ cut: true });
  await expect.poll(() => times, { timeout: 6000 }).toBe(1);
});

test('SSE: con «todo» se olvida lo que llegó en vivo, no se queda pegado', async ({ page, home }) => {
  await home.sim({ silence: true });
  await login(page, home);
  await go(page, home, '/');
  await page.waitForTimeout(800);
  await home.sim({ event: 'state', data: { device: uid(12), state: 'down', since: new Date().toISOString() } });
  await expect(page.getByRole('button', { name: 'Televisión, caído' })).toBeVisible();
  await home.sim({ event: 'inventory', data: { object: 'all', id: '', revision: 0 } });
  await expect(page.getByRole('button', { name: 'Televisión, en línea' })).toBeVisible();
});

for (const role of ['viewer', 'wall'] as const) {
  test(`comparar: a ${role} no se le ofrece ahora ni arranque, y una liga vieja no los pide`, async ({ page, home }) => {
    if (role === 'viewer') await login(page, home, 'viewer');
    else { await page.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1')); await page.goto(`${home.base}/wall`); await page.evaluate(() => fetch('/api/v1/session/wall', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"key":"ok"}' })); }
    const requested: string[] = [];
    page.on('request', (r) => { if (r.url().includes('/compare')) requested.push(r.url()); });
    await go(page, home, '/operations/backups');
    const op = await page.getByLabel('Primera configuración').first().locator('option').allInnerTexts();
    expect(op.length).toBeGreaterThan(1);
    expect(op.join()).not.toMatch(/corre ahora|arranque/);
    await page.getByRole('button', { name: 'Comparar', exact: true }).first().click();
    await expect(page.locator('.comp .account')).toContainText('cambiada');
    await go(page, home, '/operations/backups?device=switch&a=20261122-120004&b=now');
    await expect(page.getByText(/solo de quien administra/)).toBeVisible();
    expect(requested.filter((u) => /ahora|arranque/.test(u.split('?')[1] ?? ''))).toEqual([]);
  });
}

test('editor: ni el panel ni los mandos tapan tarjetas', async ({ page, home }) => {
  for (const [w, h] of [[1920, 1080], [1366, 1024], [834, 1194]] as const) {
    await page.setViewportSize({ width: w, height: h });
    await login(page, home);
    await go(page, home, '/network');
    await page.locator('.svelte-flow__node-device').first().waitFor();
    await page.waitForTimeout(700);
    await page.locator(`.svelte-flow__node[data-id="${uid(6)}"]`).click();
    await page.waitForTimeout(500);
    const covers = () => page.evaluate(() => {
      const over = [...document.querySelectorAll('.editor aside, .editor .controls > *')].map((e) => e.getBoundingClientRect());
      return [...document.querySelectorAll('.svelte-flow__node-device')].filter((n) => { const b = n.getBoundingClientRect(), z = document.querySelector('.canvas')!.getBoundingClientRect(); if (b.right < z.left || b.left > z.right || b.bottom < z.top || b.top > z.bottom) return true; return over.some((p) => Math.min(b.right, p.right) - Math.max(b.left, p.left) > 1 && Math.min(b.bottom, p.bottom) - Math.max(b.top, p.top) > 1); }).length;
    });
    expect(await covers(), `${w}×${h} con algo elegido`).toBe(0);
    await page.getByRole('button', { name: /^Poner/ }).click();
    await page.waitForTimeout(500);
    expect(await covers(), `${w}×${h} con el cajón`).toBe(0);
  }
});

test('editor: ninguna línea cruza una tarjeta, al abrir y al acomodar', async ({ page, home }) => {
  await login(page, home);
  await go(page, home, '/network');
  await page.locator('.svelte-flow__node-device').first().waitFor();
  await page.waitForTimeout(700);
  const crossings = () => page.evaluate(() => {
    const ns = [...document.querySelectorAll<HTMLElement>('.svelte-flow__node-device')].map((n) => ({ id: n.dataset.id!, b: n.getBoundingClientRect() }));
    return [...document.querySelectorAll<SVGPathElement>('path.svelte-flow__edge-path')].flatMap((p) => {
      const m = p.getScreenCTM()!, L = p.getTotalLength(), bad = new Set<string>();
      for (let d = 0; d <= L; d += 3) { const q = p.getPointAtLength(d).matrixTransform(m); for (const n of ns) if (q.x > n.b.left + 2 && q.x < n.b.right - 2 && q.y > n.b.top + 2 && q.y < n.b.bottom - 2) bad.add(n.id); }
      return [...bad].map((x) => `${p.id || p.closest('[data-id]')?.getAttribute('data-id')} cruza ${x}`);
    });
  });
  expect(await crossings()).toEqual([]);
  await page.getByRole('button', { name: 'Acomodar' }).click();
  await page.waitForTimeout(1800);
  expect(await crossings()).toEqual([]);
});

test('nada cortado con puntos suspensivos se queda sin título accesible', async ({ page, home }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1194, height: 834 });
  await login(page, home);
  const badStreams: string[] = [];
  for (const r of ROUTES) {
    await go(page, home, r);
    await page.waitForTimeout(450);
    badStreams.push(...(await page.evaluate((path) => [...document.querySelectorAll<HTMLElement>('body *')].filter((e) => { const c = getComputedStyle(e); return (c.textOverflow === 'ellipsis' || c.webkitLineClamp !== 'none') && (e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 2) && e.clientWidth > 0 && e.tagName !== 'INPUT' && !e.closest('[title]'); }).map((e) => `${path}: «${e.textContent?.trim()}»`), r)));
  }
  expect(badStreams).toEqual([]);
});

test('pared: si se pierde la sesión, espera y vuelve sola; nunca enseña un formulario sin que lo pidan', async ({ page, home }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`${home.base}/wall#key=secreta-123`);
  await expect(page.getByText('En casa')).toBeVisible();
  await home.sim({ closeSessions: true, cut: true });
  await expect(page.getByText('En casa')).toBeVisible({ timeout: 25_000 }); // the key is still in memory: it gets in again
  await expect(page.locator('input')).toHaveCount(0);
  // Reloaded, it no longer has the key: it waits without a form and, if the session comes back, carries on by itself.
  await home.sim({ closeSessions: true });
  await page.reload();
  await expect(page.getByText(/Se reintenta sola/)).toBeVisible();
  await expect(page.locator('input')).toHaveCount(0);
  await page.evaluate(() => fetch('/api/v1/session/wall', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{"key":"otra"}' }));
  await expect(page.getByText('En casa')).toBeVisible({ timeout: 25_000 });
  // Revoked key: it does not hammer it.
  await home.sim({ closeSessions: true });
  await page.reload();
  let attempts = 0;
  page.on('request', (r) => { if (r.url().endsWith('/session/wall')) attempts++; });
  await page.goto('about:blank');
  await page.goto(`${home.base}/wall#key=mala-9`);
  await page.waitForTimeout(9000);
  expect(attempts).toBe(1);
});

test('pared 24/7: miles de eventos y muchos cortes, memoria estable', async ({ page, home }) => {
  const times = Number(process.env.LONG ?? 1); // LONG=8: about 5 minutes in a row
  test.setTimeout(200_000 + times * 60_000);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`${home.base}/wall#key=ok`);
  await expect(page.getByText('En casa')).toBeVisible();
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Performance.enable');
  const measures = async () => {
    for (let i = 0; i < 3; i++) { await cdp.send('HeapProfiler.collectGarbage'); await page.waitForTimeout(150); }
    const m = Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((x) => [x.name, x.value]));
    return { mb: m.JSHeapUsedSize! / 1048576, nodes: m.Nodes!, listeners: m.JSEventListeners! };
  };
  const batch = async (n: number) => { for (let i = 0; i < n; i++) { await home.sim({ burst: 60 }); await page.waitForTimeout(90); if (i % 4 === 3) { await home.sim({ cut: true }); await page.waitForTimeout(1150); } } await page.waitForTimeout(6500); };
  await batch(12);
  const a = await measures();
  await batch(80 * times);
  const b = await measures();
  console.log(`pared: ${JSON.stringify(a)} → ${JSON.stringify(b)} tras ${4800 * times} eventos y ${20 * times} cortes`);
  expect(b.mb - a.mb).toBeLessThan(1.2);
  expect(b.nodes - a.nodes).toBeLessThan(120);
  expect(b.listeners - a.listeners).toBeLessThan(20);
  expect((await home.sim({})).listeners).toBe(1);
  await expect(page.getByText('En casa')).toBeVisible();
});
