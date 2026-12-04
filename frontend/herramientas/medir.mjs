// Cuadros, reposo y memoria en Chromium sin ventana, 1080p. Tres aparatos: esta laptop, CPU a un sexto y GPU por software con CPU a un sexto.
// Aproxima una Pi 4; no la sustituye (ADR 0005). Los cuadros salen de la traza del compositor, no de un contador en la página.
import { mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { chromium } from '@playwright/test';
import { crear } from '../simulador/servidor.mjs';
import { servir } from './servir.mjs';

const abre = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const pss = (pid) => { try { return Number(/^Pss:\s+(\d+)/m.exec(readFileSync(`/proc/${pid}/smaps_rollup`, 'utf8'))?.[1] ?? 0) / 1024; } catch { return 0; } };
const a = crear().servidor, pa = await abre(a), w = servir(`http://127.0.0.1:${pa}`), pw = await abre(w), base = `http://localhost:${pw}`;
const sim = (c) => fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(c) });
const GPU = ['--enable-gpu', '--ignore-gpu-blocklist', '--use-angle=gl-egl'];
const SIN = ['--disable-gpu', '--disable-gpu-compositing', '--disable-accelerated-2d-canvas'];
const CHROMIUM = process.env.CHROMIUM ?? '/usr/bin/chromium-browser';
const APARATOS = [['Laptop', 1, GPU], ['CPU ÷6', 6, GPU], ['CPU ÷6 + GPU por software', 6, SIN],
  // El freno de DevTools solo toca el hilo de la página; este tope (systemd) frena TODO el navegador: hilo, compositor y pintado.
  ['Todo el navegador a 70 % de un núcleo, sin GPU', 1, SIN, 'CPUQuota=70%']];
const soloNiveles = (process.env.NIVELES ?? 'base,plus,tresd').split(','), filas = [];

const cual = (process.env.APARATOS ?? '0,1,2,3').split(',').map(Number);
for (const [aparato, freno, args, tope] of APARATOS.filter((_, i) => cual.includes(i))) for (const nivel of soloNiveles) {
  let ejecutable = CHROMIUM;
  if (tope) { ejecutable = join(mkdtempSync(join(tmpdir(), 'tonatiuh-')), 'chromium'); writeFileSync(ejecutable, `#!/bin/sh\nexec systemd-run --user --scope -q -p ${tope} ${CHROMIUM} "$@"\n`, { mode: 0o755 }); }
  const nav = await chromium.launch({ executablePath: ejecutable, args: [...args, '--enable-unsafe-swiftshader'] });
  const ctx = await nav.newContext({ viewport: { width: 1920, height: 1080 } }), p = await ctx.newPage(), cdp = await ctx.newCDPSession(p), total = await nav.newBrowserCDPSession();
  await ctx.request.post(`${base}/api/v1/sesion`, { data: { usuario: 'admin', contrasena: 'x' } });
  await ctx.request.put(`${base}/api/v1/sesion/preferencias`, { data: { tema: 'oro', nivel, reducirMovimiento: false } });
  await p.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
  await sim({ silencio: true });
  if (freno > 1) await cdp.send('Emulation.setCPUThrottlingRate', { rate: freno });
  await p.goto(base);
  await p.waitForTimeout(9000);
  const gl = nivel === 'tresd' ? await p.evaluate(() => { const g = document.createElement('canvas').getContext('webgl2'), x = g?.getExtension('WEBGL_debug_renderer_info'); return x ? g.getParameter(x.UNMASKED_RENDERER_WEBGL) : 'sin WebGL'; }) : '';

  // Cuadros presentados y perdidos durante algo animado
  const traza = async (hacer, ms) => {
    const ev = [];
    const oye = (e) => ev.push(...e.value);
    total.on('Tracing.dataCollected', oye);
    await total.send('Tracing.start', { transferMode: 'ReportEvents', traceConfig: { includedCategories: ['disabled-by-default-devtools.timeline.frame', 'devtools.timeline.frame', 'devtools.timeline'] } });
    await hacer();
    await p.waitForTimeout(ms);
    const fin = new Promise((ok) => total.once('Tracing.tracingComplete', ok));
    await total.send('Tracing.end');
    await fin;
    total.off('Tracing.dataCollected', oye);
    return ev;
  };
  const cuadros = (ev) => {
    const t = ev.filter((e) => e.name === 'DrawFrame').map((e) => e.ts / 1000).sort((x, y) => x - y), d = [];
    // Solo tramos animados: un hueco de más de 400 ms es pausa, no un cuadro lento.
    for (let i = 1; i < t.length; i++) if (t[i] - t[i - 1] < 400) d.push(t[i] - t[i - 1]);
    const peor = [...d].sort((x, y) => y - x);
    return d.length < 5 ? { fps: 0, p1: 0, n: d.length } : { fps: 1000 / (d.reduce((x, y) => x + y, 0) / d.length), p1: 1000 / peor[Math.floor(d.length / 100)], n: d.length };
  };
  const r = {};
  r.particulas = cuadros(await traza(async () => { await sim({ evento: 'trafico', datos: { cuando: new Date().toISOString(), puertos: [{ puerto: 'Gi0/1', entradaBps: 9e6, salidaBps: 1e6 }] } }); }, 4500));
  r.vuelo = cuadros(await traza(() => p.locator('.piso').first().click(), 1300));
  await p.getByRole('button', { name: 'Toda la casa' }).click();
  await p.waitForTimeout(1600);
  r.contador = cuadros(await traza(() => sim({ evento: 'internet', datos: { enLinea: true, modem: true, latenciaMs: 88, perdidaPct: 0, bajadaMbps: 1, subidaMbps: 1, velocidadMedida: null, consumoBajadaBps: 947e6, consumoSubidaBps: 77e6, caidas7d: 0, caidas30d: 0, ultimaCaida: null } }), 1000));
  // las otras dos coreografías: una página con gráficas (primera vez) y abrir un detalle
  r.graficas = cuadros(await traza(() => p.evaluate(() => { const l = document.createElement('a'); l.href = '/operacion/metricas'; document.body.append(l); l.click(); l.remove(); }), 1400));
  await p.waitForTimeout(600);
  r.vista = cuadros(await traza(() => p.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Equipos' }).click(), 1400));
  await p.waitForTimeout(600);
  r.detalle = cuadros(await traza(() => p.getByRole('link', { name: /Cámara Azotea/ }).click(), 1400));
  await p.goBack();
  await p.waitForTimeout(1500);
  r.rueda = cuadros(await traza(() => cdp.send('Input.synthesizeScrollGesture', { x: 900, y: 700, yDistance: -900, speed: 900, gestureSourceType: 'mouse' }), 100));
  await p.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Casa' }).click();
  await p.waitForTimeout(9000);

  // La entrada, desde que aparece el sol (otra pestaña: la de arriba la salta)
  { const q = await ctx.newPage(); if (freno > 1) await (await ctx.newCDPSession(q)).send('Emulation.setCPUThrottlingRate', { rate: freno }); r.entrada = cuadros(await traza(() => q.goto(base, { waitUntil: 'commit' }), 3200)); await q.close(); }
  await p.bringToFront();
  await p.waitForTimeout(6000);

  // Reposo: 10 s sin nada que mostrar
  const m = async () => Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((x) => [x.name, x.value]));
  await cdp.send('Performance.enable');
  const m0 = await m(), quieto = await traza(async () => {}, 10_000), m1 = await m();
  const { processInfo } = await total.send('SystemInfo.getProcessInfo');
  const render = processInfo.filter((x) => x.type === 'renderer').map((x) => pss(x.id)), gpu = processInfo.filter((x) => /gpu/i.test(x.type)).map((x) => pss(x.id));
  const f = (x) => `${x.fps.toFixed(0)} / ${x.p1.toFixed(0)}`;
  filas.push({ aparato, nivel, 'partículas': f(r.particulas), 'vuelo a piso': f(r.vuelo), contador: f(r.contador), gráficas: f(r.graficas), 'cambio de vista': f(r.vista), detalle: f(r.detalle), entrada: f(r.entrada), rueda: f(r.rueda), 'cuadros en reposo (10 s)': quieto.filter((e) => e.name === 'DrawFrame').length, 'hilo principal en reposo': `${(((m1.TaskDuration - m0.TaskDuration) / (m1.Timestamp - m0.Timestamp)) * 100).toFixed(2)} %`, 'JS MB': +(m1.JSHeapUsedSize / 1048576).toFixed(1), 'página MB (PSS)': Math.round(Math.max(...render)), 'GPU MB (PSS)': Math.round(Math.max(0, ...gpu)) });
  if (gl) console.log(`${aparato} · WebGL: ${gl}`);
  console.log(JSON.stringify(filas.at(-1)));
  await nav.close();
}
console.table(filas);
a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
process.exit(0);
