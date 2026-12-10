// README screenshots for the launch (docs/img): the simulator only, with invented data, the UI in English.
// The simulator's example names are Spanish; here they are swapped for generic English ones on the way to the page. Needs `npm run build` first; run with `npm run capturas:lanzamiento`.
import { existsSync, mkdirSync } from 'node:fs';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { create } from '../simulator/server.mjs';
import { serve } from './serve.mjs';

const OUT = fileURLToPath(new URL('../../docs/img/', import.meta.url));
const opens = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const uid = (n) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;

// Longest first, so «Impresora de tinta» goes before «Impresora».
const NAMES = Object.entries({
  'Servidor Tonatiuh': 'Tonatiuh server', 'Estación de trabajo': 'Workstation', 'Impresora de tinta': 'Printer', 'Impresora 3D de ejemplo': '3D printer', 'Impresora de ejemplo': 'Printer',
  'Impresora 3D': '3D printer', 'Impresora de visita': 'Guest printer', 'Televisión': 'Living room TV', 'Consola': 'Game console', 'Cámara Entrada': 'Front door camera',
  'Cámara Cochera': 'Driveway camera', 'Cámara Azotea': 'Roof camera', 'Cámara anterior': 'Old camera', 'Grabador de video': 'Video recorder', 'Bocina Cocina': 'Kitchen speaker',
  'Bocina Recámara': 'Bedroom speaker', 'Lavadora': 'Washing machine', 'Router TP-Link': 'TP-Link router', 'Teléfono A': 'Phone A', 'Teléfono B': 'Phone B', 'Sensor de cisterna': 'Water tank sensor',
  'Disco de red': 'Network drive', 'Foco del pasillo': 'Hallway light', 'AP Norte': 'AP North', 'AP Centro': 'AP Middle', 'AP Sur': 'AP South', 'AP Azotea': 'AP Roof', 'Módem': 'Modem',
  'Planta baja': 'Ground floor', 'Primer piso': 'First floor', 'Jardín': 'Garden', 'Comedor': 'Dining room', 'Lavandería': 'Laundry', 'Cocina': 'Kitchen', 'Recámara 1': 'Bedroom 1',
  'Recámara 2': 'Bedroom 2', 'Baño': 'Bathroom', 'Pasillo': 'Hallway', 'Terraza': 'Terrace', 'llega de la planta baja': 'to the ground floor', 'de la recámara 2': 'en-suite', 'compartido': 'shared',
  'Fabricante Ejemplo': 'Example Corp', 'Norte Electrónica': 'North Electronics', 'Luz y Señal': 'Light & Signal', 'Obsidiana Labs': 'Obsidian Labs', 'Pantalla de la sala': 'Living room screen',
  'Administrador': 'Administrator', 'Lectora': 'Reader', 'Internet de Ejemplo': 'Example ISP', 'RedEjemplo': 'HomeWiFi', 'MiRed': 'HomeWiFi', 'Vigilancia': 'Cameras', 'préstamo': 'borrowed',
  'Se cayó internet': 'Internet went down', 'iPad': 'Tablet', 'Soporte de pared': 'Wall bracket', 'Fuera': 'Away',
  'No contesta desde hace 47 minutos': 'Not answering for 47 minutes', 'Su corriente; es el más lejano del AP Centro': 'Its power supply; it is the farthest from AP Middle',
  'Enlazó a 100 Mb/s y suma 14 errores': 'Linked at 100 Mb/s with 14 errors', 'El cable de la consola': 'The console cable', 'La reserva en el módem': 'The reservation on the modem',
  'Contesta en 192.0.2.26 y se esperaba 192.0.2.40': 'Answers at 192.0.2.26; 192.0.2.40 was expected', 'Tardó más de 10 s en contestar': 'Took more than 10 s to answer',
  'Nada, si fue a propósito': 'Nothing, if it was on purpose', 'Lo que corre no es lo que está guardado': 'What is running is not what is saved', 'Alguien tocó la configuración': 'Someone changed the configuration',
  'Se guardó la configuración': 'The configuration was saved', 'Revisar el cable y el conector, y probar otro puerto': 'Check the cable and the connector, and try another port',
  'Decide qué equipos pueden preguntar y ponles una lista.': 'Decide which devices may ask, and give them a list.', 'Se cayó solo el puerto Gi0/7': 'Only port Gi0/7 went down',
  'El resto del switch siguió con enlace.': 'The rest of the switch kept its links.', 'Cayeron a la vez el switch, los AP y el módem.': 'The switch, the APs and the modem went down together.',
  'El módem contestó todo el tiempo y la casa siguió: fue del proveedor.': 'The modem answered the whole time and the house kept going: it was the ISP.', 'No contesta por RESTCONF': 'Not answering over RESTCONF', 'Patio': 'Patio', 'Calle': 'Street', 'Escalera': 'Stairs', 'Oficina': 'Office', 'Sala': 'Living room',
}).sort((a, b) => b[0].length - a[0].length);
// Only fields people read as names or prose; ids, enum values and every other field reach the page as the simulator sent them.
const FIELDS = new Set(['name', 'vendor', 'where', 'ap', 'description', 'ssid', 'ssids', 'labels', 'title', 'review', 'note', 'what', 'why', 'task', 'error']);
// The simulator gives every fifth device to «Oficina», a washing machine included: here only work devices belong to the office.
const OFFICE = new Set(['computer', 'laptop', 'printer']);
const changes = (s) => { for (const [a, b] of NAMES) s = s.split(a).join(b); return s; };
const names = (v) => (typeof v === 'string' ? changes(v) : Array.isArray(v) ? v.map(names) : passes(v));
const passes = (x) => {
  if (Array.isArray(x)) return x.map(passes);
  if (!x || typeof x !== 'object') return x;
  const y = Object.fromEntries(Object.entries(x).map(([k, v]) => [k, k === 'texts' ? v : FIELDS.has(k) ? names(v) : passes(v)]));
  if (typeof y.owner === 'string' && y.owner) y.owner = OFFICE.has(y.type) ? 'Office' : 'Home';
  return y;
};

const sim = create().server, pa = await opens(sim), web = serve(`http://127.0.0.1:${pa}`), pw = await opens(web), base = `http://localhost:${pw}`;
// CHROMIUM, else the first Chromium on PATH, else Playwright's own browser.
const inPath = (n) => (process.env.PATH ?? '').split(delimiter).map((d) => join(d, n)).find((f) => existsSync(f));
const nav = await chromium.launch({ executablePath: process.env.CHROMIUM || ['chromium-browser', 'chromium', 'google-chrome'].map(inPath).find(Boolean) });
const adjusts = (or) => fetch(`http://127.0.0.1:${pa}/__sim`, { method: 'POST', body: JSON.stringify(or) });
mkdirSync(OUT, { recursive: true });

async function context({ width = 1440, height = 900, mobile = false } = {}) {
  const c = await nav.newContext({ viewport: { width: width, height: height }, deviceScaleFactor: mobile ? 2 : 1, locale: 'en-US', timezoneId: 'UTC', reducedMotion: 'reduce' });
  await c.route('**/api/v1/**', async (r) => {
    if (r.request().url().includes('/api/v1/events')) return r.fallback(); // the live stream goes through untouched
    const x = await r.fetch();
    if (!(x.headers()['content-type'] ?? '').includes('application/json')) return r.fulfill({ response: x });
    const t = await x.text();
    const j = t ? passes(JSON.parse(t)) : null;
    if (j?.preferences) j.preferences.language = 'en'; // every session, the wall's too, in English
    return r.fulfill({ response: x, body: j ? JSON.stringify(j) : t });
  });
  const p = await c.newPage();
  await p.addInitScript(() => { sessionStorage.setItem('tonatiuh.intro', '1'); localStorage.setItem('tonatiuh.language', 'en'); });
  return { c, p };
}
async function enters(p, user = 'admin') {
  await p.goto(`${base}/`);
  await p.evaluate(async (u) => { const h = { 'content-type': 'application/json' }; await fetch('/api/v1/session', { method: 'POST', headers: h, body: JSON.stringify({ user: u, password: 'x' }) }); await fetch('/api/v1/session/preferences', { method: 'PUT', headers: h, body: JSON.stringify({ theme: 'gold', level: 'base', reduceMotion: true, language: 'en' }) }); }, user);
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
    await p.goto(`${base}/`); await p.getByLabel('One-time code').fill('ABCD2345'); await p.getByRole('button', { name: 'Next' }).click();
    await snapshot(p, 'first-start', null, 800); await c.close(); }
} finally {
  await nav.close(); web.closeAllConnections(); web.close(); sim.closeAllConnections(); sim.close();
}
