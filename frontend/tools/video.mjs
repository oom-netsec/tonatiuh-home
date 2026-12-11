// Records the choreography: entering, switching sections and opening a detail. node tools/video.mjs <folder> [theme] [level] [width] [height]
// Playwright records with its own ffmpeg; if it is missing, the system one works: PLAYWRIGHT_BROWSERS_PATH=<folder with ffmpeg-1013/ffmpeg-linux>.
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';

const [, , dir, theme = 'gold', level = 'plus', an = '1366', al = '900'] = process.argv;
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const a = create().server, pa = await opens(a), w = serve(`http://127.0.0.1:${pa}`), pw = await opens(w), base = `http://localhost:${pw}`;
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser', args: ['--enable-gpu', '--ignore-gpu-blocklist', '--use-angle=gl-egl'] });
const v = { width: +an, height: +al };
const ctx = await nav.newContext({ viewport: v, recordVideo: { dir, size: v }, locale: process.env.LANGUAGE === 'en' ? 'en' : 'es', timezoneId: process.env.TZ || 'UTC' });
await ctx.request.post(`${base}/api/v1/session`, { data: { user: 'admin', password: 'x' } });
await ctx.request.put(`${base}/api/v1/session/preferences`, { data: { theme, level, reduceMotion: false } });
const p = await ctx.newPage(), en = (n, t) => p.getByRole('navigation', { name: n }).getByRole('link', { name: t }).click(), wait = (ms) => p.waitForTimeout(ms);
await p.goto(base); await wait(3600);
await en('Secciones', 'Red'); await wait(1500); await en('Vistas', 'Wi-Fi'); await wait(1700);
await en('Secciones', 'Equipos'); await wait(1400); await p.getByRole('link', { name: /Cámara Azotea/ }).click(); await wait(1900);
await p.goBack(); await wait(1100);
await en('Secciones', 'Operación'); await wait(1500); await en('Vistas', 'Métricas'); await wait(1900);
await en('Secciones', 'Casa'); await wait(1700);
const f = p.video();
await ctx.close();
console.log(await f.path());
await nav.close(); a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
process.exit(0);
