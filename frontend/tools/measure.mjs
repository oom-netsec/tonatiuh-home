// Cuadros, reposo y memoria en Chromium sin ventana, 1080p. Tres aparatos: esta laptop, CPU a un sexto y GPU por software con CPU a un sexto.
// Aproxima una Pi 4; no la sustituye (ADR 0005). Los cuadros salen de la traza del compositor, no de un contador en la página.
import { mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';

const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const pss = (pid) => { try { return Number(/^Pss:\s+(\d+)/m.exec(readFileSync(`/proc/${pid}/smaps_rollup`, 'utf8'))?.[1] ?? 0) / 1024; } catch { return 0; } };
const a = create().server, pa = await opens(a), w = serve(`http://127.0.0.1:${pa}`), pw = await opens(w), base = `http://localhost:${pw}`;
const sim = (c) => fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(c) });
const GPU = ['--enable-gpu', '--ignore-gpu-blocklist', '--use-angle=gl-egl'];
const NO = ['--disable-gpu', '--disable-gpu-compositing', '--disable-accelerated-2d-canvas'];
const CHROMIUM = process.env.CHROMIUM ?? '/usr/bin/chromium-browser';
const DEVICES = [['Laptop', 1, GPU], ['CPU ÷6', 6, GPU], ['CPU ÷6 + GPU por software', 6, NO],
  // El freno de DevTools solo toca el hilo de la página; este tope (systemd) frena TODO el navegador: hilo, compositor y pintado.
  ['Todo el navegador a 70 % de un núcleo, sin GPU', 1, NO, 'CPUQuota=70%']];
const onlyLevels = (process.env.LEVELS ?? 'base,plus,tresd').split(','), rows = [];

const which = (process.env.DEVICES ?? '0,1,2,3').split(',').map(Number);
for (const [device, throttle, args, limit] of DEVICES.filter((_, i) => which.includes(i))) for (const level of onlyLevels) {
  let executable = CHROMIUM;
  if (limit) { executable = join(mkdtempSync(join(tmpdir(), 'tonatiuh-')), 'chromium'); writeFileSync(executable, `#!/bin/sh\nexec systemd-run --user --scope -q -p ${limit} ${CHROMIUM} "$@"\n`, { mode: 0o755 }); }
  const nav = await chromium.launch({ executablePath: executable, args: [...args, '--enable-unsafe-swiftshader'] });
  const ctx = await nav.newContext({ viewport: { width: 1920, height: 1080 } }), p = await ctx.newPage(), cdp = await ctx.newCDPSession(p), total = await nav.newBrowserCDPSession();
  await ctx.request.post(`${base}/api/v1/session`, { data: { user: 'admin', password: 'x' } });
  await ctx.request.put(`${base}/api/v1/session/preferences`, { data: { theme: 'gold', level, reduceMotion: false } });
  await p.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
  await sim({ silence: true });
  if (throttle > 1) await cdp.send('Emulation.setCPUThrottlingRate', { rate: throttle });
  await p.goto(base);
  await p.waitForTimeout(9000);
  const gl = level === '3d' ? await p.evaluate(() => { const g = document.createElement('canvas').getContext('webgl2'), x = g?.getExtension('WEBGL_debug_renderer_info'); return x ? g.getParameter(x.UNMASKED_RENDERER_WEBGL) : 'sin WebGL'; }) : '';

  // Cuadros presentados y perdidos durante algo animado
  const traces = async (run, ms) => {
    const ev = [];
    const hears = (e) => ev.push(...e.value);
    total.on('Tracing.dataCollected', hears);
    await total.send('Tracing.start', { transferMode: 'ReportEvents', traceConfig: { includedCategories: ['disabled-by-default-devtools.timeline.frame', 'devtools.timeline.frame', 'devtools.timeline'] } });
    await run();
    await p.waitForTimeout(ms);
    const end = new Promise((ok) => total.once('Tracing.tracingComplete', ok));
    await total.send('Tracing.end');
    await end;
    total.off('Tracing.dataCollected', hears);
    return ev;
  };
  const frames = (ev) => {
    const t = ev.filter((e) => e.name === 'DrawFrame').map((e) => e.ts / 1000).sort((x, y) => x - y), d = [];
    // Solo tramos animados: un hueco de más de 400 ms es pausa, no un cuadro lento.
    for (let i = 1; i < t.length; i++) if (t[i] - t[i - 1] < 400) d.push(t[i] - t[i - 1]);
    const worst = [...d].sort((x, y) => y - x);
    return d.length < 5 ? { fps: 0, p1: 0, n: d.length } : { fps: 1000 / (d.reduce((x, y) => x + y, 0) / d.length), p1: 1000 / worst[Math.floor(d.length / 100)], n: d.length };
  };
  const r = {};
  r.particles = frames(await traces(async () => { await sim({ event: 'traffic', data: { when: new Date().toISOString(), ports: [{ port: 'Gi0/1', inBps: 9e6, outBps: 1e6 }] } }); }, 4500));
  r.flight = frames(await traces(() => p.locator('.floor').first().click(), 1300));
  await p.getByRole('button', { name: 'Toda la casa' }).click();
  await p.waitForTimeout(1600);
  r.counter = frames(await traces(() => sim({ event: 'internet', data: { online: true, modem: true, latencyMs: 88, lossPct: 0, downloadMbps: 1, uploadMbps: 1, measuredSpeed: null, downloadUsageBps: 947e6, uploadUsageBps: 77e6, outages7d: 0, outages30d: 0, lastOutage: null } }), 1000));
  // las otras dos coreografías: una página con gráficas (primera vez) y abrir un detalle
  r.charts = frames(await traces(() => p.evaluate(() => { const l = document.createElement('a'); l.href = '/operations/metrics'; document.body.append(l); l.click(); l.remove(); }), 1400));
  await p.waitForTimeout(600);
  r.view = frames(await traces(() => p.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click(), 1400));
  await p.waitForTimeout(600);
  r.detail = frames(await traces(() => p.getByRole('link', { name: /Cámara Azotea/ }).click(), 1400));
  await p.goBack();
  await p.waitForTimeout(1500);
  r.wheel = frames(await traces(() => cdp.send('Input.synthesizeScrollGesture', { x: 900, y: 700, yDistance: -900, speed: 900, gestureSourceType: 'mouse' }), 100));
  await p.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Casa' }).click();
  await p.waitForTimeout(9000);

  // La entrada, desde que aparece el sol (otra pestaña: la de arriba la salta)
  { const q = await ctx.newPage(); if (throttle > 1) await (await ctx.newCDPSession(q)).send('Emulation.setCPUThrottlingRate', { rate: throttle }); r.entrance = frames(await traces(() => q.goto(base, { waitUntil: 'commit' }), 3200)); await q.close(); }
  await p.bringToFront();
  await p.waitForTimeout(6000);

  // Reposo: 10 s sin nada que mostrar
  const m = async () => Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((x) => [x.name, x.value]));
  await cdp.send('Performance.enable');
  const m0 = await m(), still = await traces(async () => {}, 10_000), m1 = await m();
  const { processInfo } = await total.send('SystemInfo.getProcessInfo');
  const render = processInfo.filter((x) => x.type === 'renderer').map((x) => pss(x.id)), gpu = processInfo.filter((x) => /gpu/i.test(x.type)).map((x) => pss(x.id));
  const f = (x) => `${x.fps.toFixed(0)} / ${x.p1.toFixed(0)}`;
  rows.push({ device, level, 'partículas': f(r.particles), 'vuelo a piso': f(r.flight), counter: f(r.counter), charts: f(r.charts), 'cambio de vista': f(r.view), detail: f(r.detail), entrance: f(r.entrance), wheel: f(r.wheel), 'cuadros en reposo (10 s)': still.filter((e) => e.name === 'DrawFrame').length, 'hilo principal en reposo': `${(((m1.TaskDuration - m0.TaskDuration) / (m1.Timestamp - m0.Timestamp)) * 100).toFixed(2)} %`, 'JS MB': +(m1.JSHeapUsedSize / 1048576).toFixed(1), 'página MB (PSS)': Math.round(Math.max(...render)), 'GPU MB (PSS)': Math.round(Math.max(0, ...gpu)) });
  if (gl) console.log(`${device} · WebGL: ${gl}`);
  console.log(JSON.stringify(rows.at(-1)));
  await nav.close();
}
console.table(rows);
a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
process.exit(0);
