// Mira una vista de verdad: node herramientas/mirar.mjs /ruta salida.png [ancho alto] [usuario] [tema] [js a correr antes de la foto]
import { chromium } from '@playwright/test';
const [, , ruta, salida, an = '1920', al = '1080', usuario = 'admin', tema = 'oro', codigo = ''] = process.argv;
const nav = await chromium.launch({ executablePath: '/usr/bin/chromium-browser' });
const ctx = await nav.newContext({ viewport: { width: +an, height: +al }, locale: process.env.IDIOMA === 'en' ? 'en' : 'es', timezoneId: process.env.TZ || 'UTC' });
const p = await ctx.newPage();
p.on('console', (m) => { if (['error', 'warning'].includes(m.type())) console.log(`[${m.type()}]`, m.text().slice(0, 400)); });
p.on('pageerror', (e) => console.log('[pageerror]', e.message));
const base = process.env.BASE ?? 'http://localhost:4173';
await p.addInitScript(() => { try { sessionStorage.setItem('tonatiuh.entrada', '1'); } catch { /* nada */ } });
await p.goto(base + '/');
if (usuario !== '-') await p.evaluate(async ([u, t, t2]) => { await fetch('/api/v1/sesion', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ usuario: u, contrasena: 'x' }) }); await fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ tema: t, nivel: t2, reducirMovimiento: false }) }); }, [usuario, tema, process.env.NIVEL ?? 'base']);
await p.goto(base + ruta);
await p.waitForTimeout(+(process.env.ESPERA ?? 2200));
if (codigo) { await p.evaluate(codigo); await p.waitForTimeout(1400); }
const desborde = await p.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: innerWidth, alto: document.documentElement.scrollHeight }));
console.log(ruta, JSON.stringify(desborde));
await p.screenshot({ path: salida, fullPage: process.env.ENTERA === '1' });
await nav.close();
