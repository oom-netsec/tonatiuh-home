// Lo que de verdad se baja al abrir Casa en Base, en frío y comprimido con gzip. Falla si el JS inicial pasa de 200 kB.
import { existsSync, statSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';

const B = process.env.BUILD ?? fileURLToPath(new URL('../build', import.meta.url)), LIMIT = 200e3;
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const a = create().server, pa = await opens(a), w = serve(`http://127.0.0.1:${pa}`), pw = await opens(w);
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' });
// IDIOMA=en mide en inglés; el navegador y la cuenta, en el mismo (como cualquier día después del primero)
const language = process.env.LANGUAGE === 'en' ? 'en' : 'es', ctx = await nav.newContext({ viewport: { width: 1920, height: 1080 }, locale: language, timezoneId: process.env.TZ || 'UTC' });
await ctx.request.post(`http://localhost:${pw}/api/v1/session`, { data: { user: 'admin', password: 'x' } });
await ctx.request.put(`http://localhost:${pw}/api/v1/session/preferences`, { data: { theme: 'gold', level: 'auto', reduceMotion: false, language } });
const p = await ctx.newPage(), weights = {}, seen = new Set();
let entrance = true;
p.on('request', (r) => {
  const f = new URL(r.url()).pathname;
  if (f.startsWith('/api/') || seen.has(f)) return;
  seen.add(f);
  const path = B + (f === '/' ? '/index.html' : f), n = statSync(existsSync(`${path}.gz`) ? `${path}.gz` : path).size;
  const t = { js: 'JS', css: 'CSS', woff2: 'Fuentes', svg: 'Logo e iconos', png: 'Brillos' }[f.split('.').pop()] ?? 'HTML';
  (weights[t] ??= { n: 0, archivos: 0 }).n += n;
  weights[t].archivos++;
  if (entrance && process.env.DETAIL) console.log(String(n).padStart(8), f);
});
await p.goto(`http://localhost:${pw}/`);
await p.locator('.sheet').first().waitFor({ timeout: 10000 });
await p.waitForTimeout(3500);
entrance = false;
const initial = structuredClone(weights);
console.table(Object.fromEntries(Object.entries(initial).map(([k, v]) => [k, { 'kB gzip': +(v.n / 1000).toFixed(1), archivos: v.archivos }])));
for (const [n, f] of [['Red (editor)', '/network'], ['Operación', '/operations/backups']]) { const before = weights.JS.n; await p.evaluate((x) => { const l = document.createElement('a'); l.href = x; document.body.append(l); l.click(); }, f); await p.waitForTimeout(2000); console.log(`${n}: +${((weights.JS.n - before) / 1000).toFixed(1)} kB de JS al entrar`); }
const before = weights.JS.n;
await p.evaluate(async () => { await fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: 'gold', level: '3d', reduceMotion: false }) }); });
await p.goto(`http://localhost:${pw}/`);
await p.waitForTimeout(4000);
console.log(`3D: +${((weights.JS.n - before) / 1000).toFixed(1)} kB de JS, solo si el aparato llega a ese nivel`);
await nav.close(); a.closeAllConnections(); w.closeAllConnections(); a.close(); w.close();
const total = initial.JS.n;
console.log(`JS inicial: ${(total / 1000).toFixed(1)} kB gzip (tope 200)`);
process.exit(total > LIMIT ? 1 : 0);
