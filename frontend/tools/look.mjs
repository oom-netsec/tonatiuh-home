// Mira una vista de verdad: node herramientas/mirar.mjs /ruta salida.png [ancho alto] [usuario] [tema] [js a correr antes de la foto]
import { chromium } from '@playwright/test';
const [, , path, out, an = '1920', al = '1080', user = 'admin', theme = 'gold', code = ''] = process.argv;
const nav = await chromium.launch({ executablePath: '/usr/bin/chromium-browser' });
const ctx = await nav.newContext({ viewport: { width: +an, height: +al }, locale: process.env.LANGUAGE === 'en' ? 'en' : 'es', timezoneId: process.env.TZ || 'UTC' });
const p = await ctx.newPage();
p.on('console', (m) => { if (['error', 'warning'].includes(m.type())) console.log(`[${m.type()}]`, m.text().slice(0, 400)); });
p.on('pageerror', (e) => console.log('[pageerror]', e.message));
const base = process.env.BASE ?? 'http://localhost:4173';
await p.addInitScript(() => { try { sessionStorage.setItem('tonatiuh.intro', '1'); } catch { /* nada */ } });
await p.goto(base + '/');
if (user !== '-') await p.evaluate(async ([u, t, t2]) => { await fetch('/api/v1/session', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ user: u, password: 'x' }) }); await fetch('/api/v1/session/preferences', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ theme: t, level: t2, reduceMotion: false }) }); }, [user, theme, process.env.LEVEL ?? 'base']);
await p.goto(base + path);
await p.waitForTimeout(+(process.env.WAIT ?? 2200));
if (code) { await p.evaluate(code); await p.waitForTimeout(1400); }
const overflow = await p.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: innerWidth, height: document.documentElement.scrollHeight }));
console.log(path, JSON.stringify(overflow));
await p.screenshot({ path: out, fullPage: process.env.WHOLE === '1' });
await nav.close();
