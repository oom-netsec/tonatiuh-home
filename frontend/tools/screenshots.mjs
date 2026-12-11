// Manual screenshots (docs/screenshots in English, docs/es/capturas in Spanish): from the simulator only, with example data. Chromium PNGs (no EXIF). Needs `npm run build` first.
import { mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';
import { englishDemo } from './english-demo.mjs';

// `node tools/screenshots.mjs tutorials`: the tutorials' screenshots, in docs/img/tutorials/<language>/.
const TUTORIALS = process.argv[2] === 'tutorials';
const OUT = TUTORIALS ? { en: fileURLToPath(new URL('../../docs/img/tutorials/en/', import.meta.url)), es: fileURLToPath(new URL('../../docs/img/tutorials/es/', import.meta.url)) } : { en: fileURLToPath(new URL('../../docs/screenshots/', import.meta.url)), es: fileURLToPath(new URL('../../docs/es/capturas/', import.meta.url)) };
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));

/** nombre, ruta, ¿con sesión?, lo que se hace antes de la foto */
const VIEWS = [
  ['first-run-code', '/first-run', false, async () => {}],
  ['first-run-speed', '/first-run', false, async (p, t) => {
    await p.getByRole('textbox').first().fill('ABCD2345'); await p.keyboard.press('Enter');
    await p.getByRole('button', { name: t.follow }).click();
    await p.getByRole('textbox').nth(0).fill('casa'); await p.locator('input[type=password]').nth(0).fill('una-contrasena-larga'); await p.locator('input[type=password]').nth(1).fill('una-contrasena-larga');
    await p.getByRole('button', { name: t.follow }).click();
    await p.locator('input[type=password]').nth(0).fill('246810'); await p.locator('input[type=password]').nth(1).fill('246810');
    await p.getByRole('button', { name: t.follow }).click();
  }],
  ['first-run-fingerprint', '/first-run', false, async (p, t) => {
    await p.getByRole('button', { name: t.follow }).click(); await p.getByRole('button', { name: t.finish }).click();
  }],
  ['home', '/', true, async () => {}],
  ['on-your-network', '/devices/on-your-network', true, async () => {}],
  ['provider', '/operations/provider', true, async () => {}],
  ['health', '/operations', true, async () => {}],
  ['cameras', '/cameras', true, async () => {}],
  ['users', '/settings/users', true, async () => {}],
];
const TEXT = { es: { follow: 'Seguir', finish: 'Terminar', setUp: 'Configurar la conexión', printerIp: /^IP de la impresora/, test: 'Probar conexión', agent: 'Agente', addAgent: 'Dar de alta el agente', add: /^Dar de alta/ }, en: { follow: 'Next', finish: 'Finish', setUp: 'Set up the connection', printerIp: /^Printer IP \(/, test: 'Test connection', agent: 'Agent', addAgent: 'Add the agent', add: /^Add/ } };
const uid = (n) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;
/** Scroll so the section's heading sits under the top bar, not behind it. */
const top = (l) => l.evaluate((e) => scrollTo(0, e.getBoundingClientRect().top + scrollY - 90));
const printer = async (p) => { await p.getByRole('searchbox').fill('ipp'); await p.locator('.results button').first().click(); };
/** Tutorials (docs/tutorials and docs/es/tutorials): one per «screenshot:» placeholder. */
const TUTORIAL_VIEWS = [
  ['first-device-printer', '/devices/connectors/add', true, printer],
  ['first-device-test', '/devices/connectors/add', true, async (p, t) => {
    await printer(p); await p.getByRole('button', { name: t.setUp }).click();
    await p.getByLabel(t.printerIp).fill('192.0.2.76'); await p.getByRole('button', { name: t.test }).click(); await p.locator('.t-ok').waitFor();
  }],
  ['your-router-home', '/', true, async () => {}],
  ['your-router-controllers', '/network/controllers', true, async () => {}],
  ['managed-switch-ports', '/network/switch', true, async () => {}],
  ['aps-or-controller-wifi', '/network/wifi', true, async () => {}],
  ['camera-cameras', '/cameras', true, async () => {}],
  ['pc-agent-credentials', `/devices/${uid(8)}`, true, async (p, t) => {
    const s = p.getByRole('region', { name: t.agent }); await s.getByRole('button', { name: t.addAgent }).click();
    const d = p.getByRole('dialog'); await d.getByLabel('PIN').fill('1234'); await d.getByRole('button', { name: t.add }).click(); await d.waitFor({ state: 'detached' });
    await top(s);
  }],
  ['pc-agent-device', `/devices/${uid(7)}`, true, async (p, t) => { await top(p.getByRole('region', { name: t.agent })); }],
];

const servers = [];
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' });
try {
  for (const language of ['es', 'en']) {
    const dir = OUT[language];
    mkdirSync(dir, { recursive: true });
    // A simulator of its own per language: what one language does (an agent added) does not show up in the other.
    const sim = create().server, pa = await opens(sim), web = serve(`http://127.0.0.1:${pa}`), pw = await opens(web), base = `http://localhost:${pw}`;
    servers.push(web, sim);
    await fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify({ firstRun: !TUTORIALS, silence: true }) });
    const ctx = await nav.newContext({ viewport: { width: 1280, height: 800 }, locale: language, timezoneId: 'UTC', reducedMotion: 'reduce' });
    if (language === 'en') await englishDemo(ctx); // English screens with English demo data (audit 0.4 D25)
    const p = await ctx.newPage();
    await p.addInitScript((i) => { sessionStorage.setItem('tonatiuh.intro', '1'); localStorage.setItem('tonatiuh.language', i); }, language);
    let inside = false;
    for (const [name, path, session, before] of TUTORIALS ? TUTORIAL_VIEWS : VIEWS) {
      if (session && !inside) {
        inside = true;
        await p.goto(`${base}/`);
        await p.evaluate(async (i) => { const h = { 'content-type': 'application/json' }; await fetch('/api/v1/session', { method: 'POST', headers: h, body: JSON.stringify({ user: 'admin', password: 'x' }) }); await fetch('/api/v1/session/preferences', { method: 'PUT', headers: h, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: true, language: i }) }); }, language);
      }
      if (!name.startsWith('first-run-') || name === 'first-run-code') await p.goto(base + path);
      await p.locator('h1').first().waitFor();
      await before(p, TEXT[language]);
      await p.waitForTimeout(1500);
      await p.screenshot({ path: `${dir}${name}.png` });
      console.log(`${language}/${name}.png`);
    }
    await ctx.close();
  }
} finally {
  await nav.close(); for (const x of servers) { x.closeAllConnections(); x.close(); }
}
