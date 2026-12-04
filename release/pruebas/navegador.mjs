// La interfaz de verdad en Chromium: entra, abre Cámaras, ve la cámara falsa en vivo, y si go2rtc se reinicia vuelve sola. Sin avisos de CSP.
// Uso: navegador.mjs <url> <archivo con la contraseña> <carpeta temporal> [orden que reinicia go2rtc…]   (NODE_EXTRA_CA_CERTS = la CA de prueba)
import { spawn, spawnSync } from 'node:child_process';
import { once } from 'node:events';
import { readFileSync } from 'node:fs';
const [, , url, clave, carpeta, ...reinicio] = process.argv;
const r = await fetch(`${url}/api/v1/sesion`, { method: 'POST', headers: { 'content-type': 'application/json', origin: url, 'sec-fetch-site': 'same-origin' }, body: JSON.stringify({ usuario: 'jefe', contrasena: readFileSync(clave, 'utf8').trim() }) });
if (!r.ok) { console.log('  ✗ entrar', r.status); process.exit(1); }
const cookie = /__Host-tonatiuh=([^;]+)/.exec(r.headers.get('set-cookie'))[1];
// --ignore-certificate-errors solo en este Chromium: el certificado ya lo comprobó fetch con la CA
const p = spawn('chromium-browser', ['--headless=new', '--no-sandbox', '--disable-gpu', '--ignore-certificate-errors', '--autoplay-policy=no-user-gesture-required', '--disable-features=WebRtcHideLocalIpsWithMdns', '--window-size=1280,900', '--remote-debugging-port=0', `--user-data-dir=${carpeta}`, 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
const salir = (c) => { p.kill('SIGKILL'); process.exit(c); };
setTimeout(() => { console.log('  ✗ se agotó el tiempo'); salir(1); }, 400000).unref();
let err = ''; const base = await new Promise((f) => p.stderr.on('data', (d) => { err += d; const m = /ws:\/\/[^\s]+/.exec(err); if (m) f(m[0]); }));
const ws = new WebSocket((await (await fetch(`http://${new URL(base).host}/json/list`)).json()).find((x) => x.type === 'page').webSocketDebuggerUrl); await once(ws, 'open');
let n = 0; const espera = new Map(), avisos = [];
ws.onmessage = (e) => { const x = JSON.parse(e.data); if (x.id) espera.get(x.id)?.(x.result ?? x); else if (x.method === 'Log.entryAdded' && /Content Security Policy/i.test(x.params.entry.text)) avisos.push(x.params.entry.text.slice(0, 200)); };
const cdp = (method, params = {}) => new Promise((f) => { espera.set(++n, f); ws.send(JSON.stringify({ id: n, method, params })); });
const js = async (expression) => (await cdp('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })).result?.value;
const dormir = (ms) => new Promise((f) => setTimeout(f, ms));
for (const d of ['Page', 'Log', 'Network']) await cdp(`${d}.enable`);
await cdp('Network.setCookie', { name: '__Host-tonatiuh', value: cookie, url, path: '/', secure: true, httpOnly: true, sameSite: 'Strict' });
await cdp('Page.navigate', { url: `${url}/camaras` }); await dormir(4000);
// la cámara de ensayo está sola o entre otras: se abre en grande
await js(`(() => { const c = [...document.querySelectorAll('.camara')].find((x) => x.textContent.includes('Cámara de ensayo')); c?.querySelector('.toca')?.click(); return !!c; })()`);
const avanza = async (tope) => {
  const fin = Date.now() + tope; let antes = -1;
  while (Date.now() < fin) {
    const t = await js(`(() => { const v = [...document.querySelectorAll('video')].filter((x) => x.videoWidth && !x.paused && getComputedStyle(x).opacity > 0.5); return v.length ? [Math.max(...v.map((x) => x.currentTime)), v[0].videoWidth, v[0].videoHeight, v.map((x) => x.getVideoPlaybackQuality().totalVideoFrames).sort((a, b) => b - a)[0]] : null; })()`);
    if (t && antes >= 0 && t[3] > antes + 10) return t;
    antes = t ? t[3] : -1; await dormir(2000);
  }
  return null;
};
const t = await avanza(60000);
if (!t) { console.log('  ✗ no hay video:', await js('document.body.innerText.slice(0, 600)'), avisos); salir(1); }
console.log(`  ✓ video en la interfaz: ${t[1]}×${t[2]}, ${t[3]} cuadros`);
if (reinicio.length) {
  spawnSync(reinicio[0], reinicio.slice(1)); await dormir(3000); const t0 = Date.now();
  const u = await avanza(260000);
  if (!u) { console.log('  ✗ tras reiniciar go2rtc no volvió:', await js('document.body.innerText.slice(0, 600)')); salir(1); }
  console.log(`  ✓ go2rtc reiniciado: la interfaz vuelve sola a los ${Math.round((Date.now() - t0) / 1000)} s`);
}
if (avisos.length) { console.log('  ✗ CSP:', avisos); salir(1); }
console.log('  ✓ sin avisos de CSP'); salir(0);
