// Graba la coreografía: entrar, cambiar de sección y abrir un detalle. node herramientas/video.mjs <carpeta> [tema] [nivel] [ancho] [alto]
// Playwright graba con su ffmpeg; si no está, sirve el del sistema: PLAYWRIGHT_BROWSERS_PATH=<carpeta con ffmpeg-1013/ffmpeg-linux>.
import { chromium } from '@playwright/test';
import { crear } from '../simulador/servidor.mjs';
import { servir } from './servir.mjs';

const [, , dir, tema = 'oro', nivel = 'plus', an = '1366', al = '900'] = process.argv;
const abre = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const a = crear().servidor, pa = await abre(a), w = servir(`http://127.0.0.1:${pa}`), pw = await abre(w), base = `http://localhost:${pw}`;
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser', args: ['--enable-gpu', '--ignore-gpu-blocklist', '--use-angle=gl-egl'] });
const v = { width: +an, height: +al };
const ctx = await nav.newContext({ viewport: v, recordVideo: { dir, size: v }, locale: process.env.IDIOMA === 'en' ? 'en' : 'es', timezoneId: process.env.TZ || 'UTC' });
await ctx.request.post(`${base}/api/v1/sesion`, { data: { usuario: 'admin', contrasena: 'x' } });
await ctx.request.put(`${base}/api/v1/sesion/preferencias`, { data: { tema, nivel, reducirMovimiento: false } });
const p = await ctx.newPage(), en = (n, t) => p.getByRole('navigation', { name: n }).getByRole('link', { name: t }).click(), espera = (ms) => p.waitForTimeout(ms);
await p.goto(base); await espera(3600);
await en('Secciones', 'Red'); await espera(1500); await en('Vistas', 'Wi-Fi'); await espera(1700);
await en('Secciones', 'Equipos'); await espera(1400); await p.getByRole('link', { name: /Cámara Azotea/ }).click(); await espera(1900);
await p.goBack(); await espera(1100);
await en('Secciones', 'Operación'); await espera(1500); await en('Vistas', 'Métricas'); await espera(1900);
await en('Secciones', 'Casa'); await espera(1700);
const f = p.video();
await ctx.close();
console.log(await f.path());
await nav.close(); a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
process.exit(0);
