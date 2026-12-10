// Manual screenshots (docs/screenshots in English, docs/es/capturas in Spanish): solo del simulador, con datos de ejemplo. PNG de Chromium (sin EXIF). Pide `npm run build` antes.
import { mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';

const OUT = { en: fileURLToPath(new URL('../../docs/screenshots/', import.meta.url)), es: fileURLToPath(new URL('../../docs/es/capturas/', import.meta.url)) };
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));

/** nombre, ruta, ¿con sesión?, lo que se hace antes de la foto */
const VIEWS = [
  ['asistente-codigo', '/first-run', false, async () => {}],
  ['asistente-velocidad', '/first-run', false, async (p, t) => {
    await p.getByRole('textbox').first().fill('ABCD2345'); await p.keyboard.press('Enter');
    await p.getByRole('button', { name: t.follow }).click();
    await p.getByRole('textbox').nth(0).fill('casa'); await p.locator('input[type=password]').nth(0).fill('una-contrasena-larga'); await p.locator('input[type=password]').nth(1).fill('una-contrasena-larga');
    await p.getByRole('button', { name: t.follow }).click();
    await p.locator('input[type=password]').nth(0).fill('246810'); await p.locator('input[type=password]').nth(1).fill('246810');
    await p.getByRole('button', { name: t.follow }).click();
  }],
  ['asistente-huella', '/first-run', false, async (p, t) => {
    await p.getByRole('button', { name: t.follow }).click(); await p.getByRole('button', { name: t.finish }).click();
  }],
  ['portada', '/', true, async () => {}],
  ['en-tu-red', '/devices/on-your-network', true, async () => {}],
  ['proveedor', '/operations/provider', true, async () => {}],
  ['salud', '/operations', true, async () => {}],
  ['camaras', '/cameras', true, async () => {}],
  ['usuarios', '/settings/users', true, async () => {}],
  ['add-device-search', '/devices/connectors/add', true, async (p) => { await p.getByRole('searchbox').fill('tp-link'); }],
  ['add-device-entry', '/devices/connectors/add', true, async (p) => { await p.getByRole('searchbox').fill('9800'); await p.locator('.results button').first().click(); }],
];
const TEXT = { es: { follow: 'Seguir', finish: 'Terminar' }, en: { follow: 'Next', finish: 'Finish' } };

const sim = create().server, pa = await opens(sim), web = serve(`http://127.0.0.1:${pa}`), pw = await opens(web), base = `http://localhost:${pw}`;
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' });
try {
  for (const language of ['es', 'en']) {
    const dir = OUT[language];
    mkdirSync(dir, { recursive: true });
    await fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify({ firstRun: true, silence: true }) });
    const ctx = await nav.newContext({ viewport: { width: 1280, height: 800 }, locale: language, timezoneId: 'UTC', reducedMotion: 'reduce' });
    const p = await ctx.newPage();
    await p.addInitScript((i) => { sessionStorage.setItem('tonatiuh.intro', '1'); localStorage.setItem('tonatiuh.language', i); }, language);
    let inside = false;
    for (const [name, path, session, before] of VIEWS) {
      if (session && !inside) {
        inside = true;
        await p.goto(`${base}/`);
        await p.evaluate(async (i) => { const h = { 'content-type': 'application/json' }; await fetch('/api/v1/session', { method: 'POST', headers: h, body: JSON.stringify({ user: 'admin', password: 'x' }) }); await fetch('/api/v1/session/preferences', { method: 'PUT', headers: h, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: true, language: i }) }); }, language);
      }
      if (!name.startsWith('asistente-') || name === 'asistente-codigo') await p.goto(base + path);
      await p.locator('h1').first().waitFor();
      await before(p, TEXT[language]);
      await p.waitForTimeout(1500);
      await p.screenshot({ path: `${dir}${name}.png` });
      console.log(`${language}/${name}.png`);
    }
    await ctx.close();
  }
} finally {
  await nav.close(); web.closeAllConnections(); web.close(); sim.closeAllConnections(); sim.close();
}
