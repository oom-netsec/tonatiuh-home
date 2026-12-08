// Manual screenshots (docs/screenshots in English, docs/es/capturas in Spanish): solo del simulador, con datos de ejemplo. PNG de Chromium (sin EXIF). Pide `npm run build` antes.
import { mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { crear } from '../simulador/servidor.mjs';
import { servir } from './servir.mjs';

const SALIDA = { en: fileURLToPath(new URL('../../docs/screenshots/', import.meta.url)), es: fileURLToPath(new URL('../../docs/es/capturas/', import.meta.url)) };
const abre = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));

/** nombre, ruta, ¿con sesión?, lo que se hace antes de la foto */
const VISTAS = [
  ['asistente-codigo', '/primer-arranque', false, async () => {}],
  ['asistente-velocidad', '/primer-arranque', false, async (p, t) => {
    await p.getByRole('textbox').first().fill('ABCD2345'); await p.keyboard.press('Enter');
    await p.getByRole('button', { name: t.seguir }).click();
    await p.getByRole('textbox').nth(0).fill('casa'); await p.locator('input[type=password]').nth(0).fill('una-contrasena-larga'); await p.locator('input[type=password]').nth(1).fill('una-contrasena-larga');
    await p.getByRole('button', { name: t.seguir }).click();
    await p.locator('input[type=password]').nth(0).fill('246810'); await p.locator('input[type=password]').nth(1).fill('246810');
    await p.getByRole('button', { name: t.seguir }).click();
  }],
  ['asistente-huella', '/primer-arranque', false, async (p, t) => {
    await p.getByRole('button', { name: t.seguir }).click(); await p.getByRole('button', { name: t.terminar }).click();
  }],
  ['portada', '/', true, async () => {}],
  ['en-tu-red', '/equipos/en-tu-red', true, async () => {}],
  ['proveedor', '/operacion/proveedor', true, async () => {}],
  ['salud', '/operacion', true, async () => {}],
  ['camaras', '/camaras', true, async () => {}],
  ['usuarios', '/ajustes/usuarios', true, async () => {}],
];
const TEXTO = { es: { seguir: 'Seguir', terminar: 'Terminar' }, en: { seguir: 'Next', terminar: 'Finish' } };

const sim = crear().servidor, pa = await abre(sim), web = servir(`http://127.0.0.1:${pa}`), pw = await abre(web), base = `http://localhost:${pw}`;
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' });
try {
  for (const idioma of ['es', 'en']) {
    const dir = SALIDA[idioma];
    mkdirSync(dir, { recursive: true });
    await fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify({ primerArranque: true, silencio: true }) });
    const ctx = await nav.newContext({ viewport: { width: 1280, height: 800 }, locale: idioma, timezoneId: 'UTC', reducedMotion: 'reduce' });
    const p = await ctx.newPage();
    await p.addInitScript((i) => { sessionStorage.setItem('tonatiuh.entrada', '1'); localStorage.setItem('tonatiuh.idioma', i); }, idioma);
    let dentro = false;
    for (const [nombre, ruta, sesion, antes] of VISTAS) {
      if (sesion && !dentro) {
        dentro = true;
        await p.goto(`${base}/`);
        await p.evaluate(async (i) => { const h = { 'content-type': 'application/json' }; await fetch('/api/v1/sesion', { method: 'POST', headers: h, body: JSON.stringify({ usuario: 'admin', contrasena: 'x' }) }); await fetch('/api/v1/sesion/preferencias', { method: 'PUT', headers: h, body: JSON.stringify({ tema: 'oro', nivel: 'base', reducirMovimiento: true, idioma: i }) }); }, idioma);
      }
      if (!nombre.startsWith('asistente-') || nombre === 'asistente-codigo') await p.goto(base + ruta);
      await p.locator('h1').first().waitFor();
      await antes(p, TEXTO[idioma]);
      await p.waitForTimeout(1500);
      await p.screenshot({ path: `${dir}${nombre}.png` });
      console.log(`${idioma}/${nombre}.png`);
    }
    await ctx.close();
  }
} finally {
  await nav.close(); web.closeAllConnections(); web.close(); sim.closeAllConnections(); sim.close();
}
