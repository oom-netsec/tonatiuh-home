// Lo que de verdad se baja al abrir Casa en Base, en frío y comprimido con gzip. Falla si el JS inicial pasa de 200 kB.
import { existsSync, statSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { crear } from '../simulador/servidor.mjs';
import { servir } from './servir.mjs';

const B = process.env.BUILD ?? fileURLToPath(new URL('../build', import.meta.url)), TOPE = 200e3;
const abre = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const a = crear().servidor, pa = await abre(a), w = servir(`http://127.0.0.1:${pa}`), pw = await abre(w);
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' });
// IDIOMA=en mide en inglés; el navegador y la cuenta, en el mismo (como cualquier día después del primero)
const idioma = process.env.IDIOMA === 'en' ? 'en' : 'es', ctx = await nav.newContext({ viewport: { width: 1920, height: 1080 }, locale: idioma, timezoneId: process.env.TZ || 'UTC' });
await ctx.request.post(`http://localhost:${pw}/api/v1/sesion`, { data: { usuario: 'admin', contrasena: 'x' } });
await ctx.request.put(`http://localhost:${pw}/api/v1/sesion/preferencias`, { data: { tema: 'oro', nivel: 'auto', reducirMovimiento: false, idioma } });
const p = await ctx.newPage(), pesos = {}, vistos = new Set();
let entrada = true;
p.on('request', (r) => {
  const f = new URL(r.url()).pathname;
  if (f.startsWith('/api/') || vistos.has(f)) return;
  vistos.add(f);
  const ruta = B + (f === '/' ? '/index.html' : f), n = statSync(existsSync(`${ruta}.gz`) ? `${ruta}.gz` : ruta).size;
  const t = { js: 'JS', css: 'CSS', woff2: 'Fuentes', svg: 'Logo e iconos', png: 'Brillos' }[f.split('.').pop()] ?? 'HTML';
  (pesos[t] ??= { n: 0, archivos: 0 }).n += n;
  pesos[t].archivos++;
  if (entrada && process.env.DETALLE) console.log(String(n).padStart(8), f);
});
await p.goto(`http://localhost:${pw}/`);
await p.locator('.lamina').first().waitFor({ timeout: 10000 });
await p.waitForTimeout(3500);
entrada = false;
const inicial = structuredClone(pesos);
console.table(Object.fromEntries(Object.entries(inicial).map(([k, v]) => [k, { 'kB gzip': +(v.n / 1000).toFixed(1), archivos: v.archivos }])));
for (const [n, f] of [['Red (editor)', '/red'], ['Operación', '/operacion/respaldos']]) { const antes = pesos.JS.n; await p.evaluate((x) => { const l = document.createElement('a'); l.href = x; document.body.append(l); l.click(); }, f); await p.waitForTimeout(2000); console.log(`${n}: +${((pesos.JS.n - antes) / 1000).toFixed(1)} kB de JS al entrar`); }
const antes = pesos.JS.n;
await p.evaluate(async () => { await fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: 'oro', nivel: 'tresd', reducirMovimiento: false }) }); });
await p.goto(`http://localhost:${pw}/`);
await p.waitForTimeout(4000);
console.log(`3D: +${((pesos.JS.n - antes) / 1000).toFixed(1)} kB de JS, solo si el aparato llega a ese nivel`);
await nav.close(); a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
const total = inicial.JS.n;
console.log(`JS inicial: ${(total / 1000).toFixed(1)} kB gzip (tope 200)`);
process.exit(total > TOPE ? 1 : 0);
