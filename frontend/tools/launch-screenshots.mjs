// README screenshots for the launch (docs/img): the simulator only, with invented data, the UI in English.
// The simulator's example names are Spanish; english-demo.mjs swaps them for generic English ones. Needs `npm run build` first; run with `npm run screenshots:launch`.
import { existsSync, mkdirSync } from 'node:fs';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';
import { englishDemo } from './english-demo.mjs';

// `node tools/launch-screenshots.mjs es`: the same views in Spanish, with the simulator's own Spanish names, for README.es (docs/es/img).
const ES = process.argv[2] === 'es', L = ES ? 'es' : 'en';
const OUT = fileURLToPath(new URL(ES ? '../../docs/es/img/' : '../../docs/img/', import.meta.url));
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const uid = (n) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;

const sim = create().server, pa = await opens(sim), web = serve(`http://127.0.0.1:${pa}`), pw = await opens(web), base = `http://localhost:${pw}`;
// CHROMIUM, else the first Chromium on PATH, else Playwright's own browser.
const inPath = (n) => (process.env.PATH ?? '').split(delimiter).map((d) => join(d, n)).find((f) => existsSync(f));
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM || ['chromium-browser', 'chromium', 'google-chrome'].map(inPath).find(Boolean) });
const adjusts = (or) => fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(or) });
mkdirSync(OUT, { recursive: true });

async function context({ width = 1440, height = 900, mobile = false } = {}) {
  const c = await nav.newContext({ viewport: { width: width, height: height }, deviceScaleFactor: mobile ? 2 : 1, locale: ES ? 'es-MX' : 'en-US', timezoneId: 'UTC', reducedMotion: 'reduce' });
  if (!ES) await englishDemo(c);
  const p = await c.newPage();
  await p.addInitScript((l) => { sessionStorage.setItem('tonatiuh.intro', '1'); localStorage.setItem('tonatiuh.language', l); }, L);
  return { c, p };
}
async function enters(p, user = 'admin') {
  await p.goto(`${base}/`);
  await p.evaluate(async ([u, l]) => { const h = { 'content-type': 'application/json' }; await fetch('/api/v1/session', { method: 'POST', headers: h, body: JSON.stringify({ user: u, password: 'x' }) }); await fetch('/api/v1/session/preferences', { method: 'PUT', headers: h, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: true, language: l }) }); }, [user, L]);
}
const snapshot = async (p, name, path, wait = 1800) => { if (path) await p.goto(base + path); await p.locator('h1').first().waitFor(); await p.waitForTimeout(wait); await p.screenshot({ path: `${OUT}${name}.png` }); console.log(name); };

try {
  await adjusts({ silence: true });
  { const { c, p } = await context(); await enters(p);
    await snapshot(p, 'home', '/');
    await snapshot(p, 'devices', '/devices');
    await snapshot(p, 'device', `/devices/${uid(9)}`);
    await snapshot(p, 'health', '/operations');
    await c.close(); }
  { const { c, p } = await context({ width: 390, height: 844, mobile: true }); await enters(p);
    await snapshot(p, 'phone', '/'); await c.close(); }
  { const { c, p } = await context({ width: 1440, height: 900 });
    await p.goto(`${base}/wall#key=demo-de-ensayo`); await p.locator('.wall').waitFor(); await p.waitForTimeout(2000);
    await p.screenshot({ path: `${OUT}wall.png` }); console.log('wall'); await c.close(); }
  await adjusts({ firstRun: true });
  { const { c, p } = await context();
    await p.goto(`${base}/`); await p.getByLabel(ES ? 'Código de un uso' : 'One-time code').fill('ABCD2345'); await p.getByRole('button', { name: ES ? 'Seguir' : 'Next' }).click();
    await snapshot(p, 'first-start', null, 800); await c.close(); }
} finally {
  await nav.close(); web.closeAllConnections(); web.close(); sim.closeAllConnections(); sim.close();
}
