// Starts the three real services and the fake devices, on the isolated network of rehearsal/real.sh.
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { randomBytes, randomInt } from 'node:crypto';
import { appendFileSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { networkInterfaces } from 'node:os';
import type { AddressInfo } from 'node:net';
import type { Server } from 'node:http';
import { test as t, type BrowserContext, type Page } from '@playwright/test';
import { serve } from '../../tools/serve.mjs';

// Each start in its own folder: after a failed test Playwright starts again, with a clean house.
const D = mkdtempSync(`${process.env.REHEARSAL}/c`);
const path = (n: string) => `${D}/${n}`;
const binary = (n: string) => `${process.env.REHEARSAL}/bin/${n}`;
export const sleep = (ms: number) => new Promise((f) => setTimeout(f, ms));
export async function until(what: string, f: () => Promise<unknown>, ms = 60_000) {
  const end = Date.now() + ms;
  let last: unknown;
  while (Date.now() < end) { try { if (await f()) return; } catch (x) { last = x; } await sleep(250); }
  throw new Error(`no se logró: ${what} ${last ?? ''}\n${readFileSync(path('log'), 'utf8').slice(-4000)}`);
}
const file = (n: string, v: unknown) => { writeFileSync(path(n), typeof v === 'string' ? v : JSON.stringify(v), { mode: 0o600 }); return path(n); };

export type Role = 'admin' | 'viewer' | 'wall';
export class Home {
  base = '';
  pin = String(randomInt(10_000_000, 99_999_999));
  keys = { admin: randomBytes(12).toString('hex'), viewer: randomBytes(12).toString('hex'), wall: '' };
  #cookies: Partial<Record<Role, string>> = {};
  #procs = new Map<string, ChildProcess>();
  #web?: Server;
  #eq!: { switch: number; user: string; fingerprint: string; series: string; auth: string; priv: string; mac: string };

  launch(n: string) {
    const p = spawn(binary(n), n === 'devices' ? [D] : ['-config', path(`${n}.json`)], { env: { ...process.env, ...(n === 'core' ? {} : { SSL_CERT_FILE: path('ca.pem') }) }, stdio: ['ignore', 'pipe', 'pipe'] });
    for (const s of [p.stdout, p.stderr]) s.on('data', (d) => appendFileSync(path('log'), d));
    this.#procs.set(n, p);
  }
  async stop(n: string) {
    const p = this.#procs.get(n);
    this.#procs.delete(n);
    if (p && p.exitCode === null) await new Promise((f) => { p.once('exit', f); p.kill('SIGTERM'); });
  }
  /** Dies without warning. */
  async kill(n: string) {
    const p = this.#procs.get(n);
    this.#procs.delete(n);
    if (p) await new Promise((f) => { p.once('exit', f); p.kill('SIGKILL'); });
  }
  #aTime(key: string, ...order: string[]) {
    const r = spawnSync('python3', ['-I', 'rehearsal/type-keys.py', file('types', key), '2', ...order], { encoding: 'utf8' });
    if (r.status) throw new Error(`${order[0]}: ${r.stdout}${r.stderr}`);
  }
  /** Configuration of the two that touch devices; `bambu` = unlinked if false. */
  configure(bambu: { collector: boolean; executor: boolean } = { collector: true, executor: true }) {
    const e = this.#eq, cloud = { server: 'us.mqtt.bambulab.com:8883' }, sb = `BAMBU_UID=100001\nBAMBU_SERIAL=${e.series}\nBAMBU_TOKEN=ficha-de-ensayo\n`;
    file('executor.json', { socket: path('e.sock'), key: path('key-e'), secrets: file('rw.env', `SW_RW_USER=${e.user}\nSW_RW_AUTH=${e.auth}\nSW_RW_PRIV=${e.priv}\n${sb}`), pin: path('pin.env'), protected: path('protected.json'), journal: path('diario/acciones.jsonl'), switch: '127.0.0.1', port: e.switch, tftp: '127.0.0.1:69', ownIp: '127.0.0.1', lan: ['127.0.0.0/8'], vpn: [], ...(bambu.executor ? { bambu: cloud } : {}) });
    file('collector.json', { socket: path('r.sock'), key: path('llave-r'), core: path('n.sock'), store: path('cameras'), shadow: false, modem: '192.0.2.1', probes: true, internet: true,
      secrets: file('ro.env', `SW_USER=${e.user}\nSW_AUTH=${e.auth}\nSW_PRIV=${e.priv}\nEWC_USER=lector\nEWC_PASSWORD=secreto-ewc-ensayo\nMQTT_USER=pc\nMQTT_PASSWORD=x\n${sb}`),
      switch: { host: '127.0.0.1', port: e.switch }, ewc: { url: 'https://192.0.2.3/restconf/data/', fingerprint: e.fingerprint }, upnp: { description: 'http://192.0.2.1/d.xml' },
      computer: { broker: '127.0.0.1:1883', topic: 'pc/estado', mac: e.mac, fields: { cpu: 'cpu', ram: 'ram', disk: 'disk', uptimeH: 'uptime_h', ssh: 'sshd' } }, printer: { ip: '192.0.2.76', url: 'http://192.0.2.76:631/ipp/print' },
      host: { root: '/', disk: '/' }, discovery: { socket: path('d.sock') }, go2rtc: `unix:${path('go2rtc.sock')}`, syslog: { listen: '127.0.0.1:5514', folder: path('syslog') }, ...(bambu.collector ? { bambu: cloud } : {}) });
  }
  async raise() {
    const away = Object.values(networkInterfaces()).flat().filter((i) => !i!.internal);
    if (away.length) throw new Error('esta prueba solo corre en la red aislada: npm run real');
    writeFileSync(path('log'), '');
    this.launch('devices');
    await until('los aparatos', async () => existsSync(path('devices.json')), 10_000);
    this.#eq = JSON.parse(readFileSync(path('devices.json'), 'utf8'));
    file('llave-r', randomBytes(32).toString('hex'));
    file('key-e', randomBytes(32).toString('hex'));
    file('core.json', { listen: '127.0.0.1:8080', hosts: ['localhost'], trustedProxies: [], timezone: 'UTC', data: path('data'), syslog: path('syslog'), oui: '', anchor: path('anchor.json'), internal: path('n.sock'),
      collector: { socket: path('r.sock'), key: path('llave-r') }, executor: { socket: path('e.sock'), key: path('key-e') } });
    spawnSync('mkdir', ['-p', '-m', '700', path('journal'), path('syslog')]);
    this.configure();
    const i = spawnSync(binary('core'), ['-config', path('core.json'), '-import', 'rehearsal/inventory.yaml', '-home', 'simulator/example-home.yaml', '-protected', path('protected.json')], { encoding: 'utf8' });
    if (i.status) throw new Error(i.stderr);
    this.#aTime(this.keys.admin, binary('core'), '-config', path('core.json'), '-create-admin', 'admin');
    this.#aTime(this.pin, binary('executor'), '-new-pin', path('pin.env'));
    for (const n of ['executor', 'core', 'collector']) this.launch(n);
    this.#web = serve('http://127.0.0.1:8080') as Server;
    const w = await new Promise<number>((ok) => this.#web!.listen(0, '127.0.0.1', () => ok((this.#web!.address() as AddressInfo).port)));
    this.base = `http://localhost:${w}`;
    await until('que conteste el núcleo', async () => (await fetch(`${this.base}/api/v1/live`)).ok, 20_000);
    await this.login('admin');
    // the rehearsal house, registered through the API as the owner would do it
    for (const [name, type, m, or] of [['Impresora 3D de ejemplo', 'printer3d', 0x50, {}], ['Impresora de ejemplo', 'printer', 0x51, { monitoring: { type: 'ping', port: null, quality: false, offOnPurpose: true } }], ['Computadora de ejemplo', 'computer', 0x99, {}], ['Router de ejemplo', 'router', 0x52, {}], ['Servidor de ejemplo', 'server', 0x54, {}]] as const)
      await this.request('admin', 'POST', '/devices', { name, type, macs: [`00:00:5e:00:53:${m.toString(16)}`], ...or });
    await this.request('admin', 'POST', '/settings/users', { user: 'viewer', name: 'Lector', role: 'viewer', password: this.keys.viewer }, true);
    this.keys.wall = (await this.request('admin', 'POST', '/settings/walls', { name: 'Pared de ensayo' }, true)).key;
    await this.login('viewer');
    await this.login('wall');
    // These tests read the Spanish screens; since 0.4 a new account starts in English.
    for (const r of ['admin', 'viewer'] as const) await this.request(r, 'PUT', '/session/preferences', { theme: 'gold', level: 'base', reduceMotion: false, language: 'es' });
    await this.list(['printer', 'neighbors']);
  }
  /** Each source has given its first reading (the slow ones, after restarting the core, up to 5 min: not waited for). */
  list = (also: string[] = []) => until('la primera lectura', async () => { const f = new Set((await this.request('viewer', 'GET', '/settings/sources')).filter((x: any) => x.lastGood).map((x: any) => x.id)); return ['switch', 'ewc', 'probes', 'internet', 'host', 'cameras', 'bambu', 'computer', ...also].every((x) => f.has(x)); }, 100_000);
  async login(r: Role) {
    const x = await fetch(`${this.base}/api/v1/session${r === 'wall' ? '/wall' : ''}`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(r === 'wall' ? { key: this.keys.wall } : { user: r, password: this.keys[r] }) });
    if (!x.ok) throw new Error(`entrar ${r}: ${x.status} ${await x.text()}`);
    this.#cookies[r] = /__Host-tonatiuh=([^;]+)/.exec(x.headers.get('set-cookie')!)![1];
  }
  async request(r: Role, method: string, path: string, body?: unknown, pin = false): Promise<any> {
    const x = await fetch(`${this.base}/api/v1${path}`, { method: method, headers: { cookie: `__Host-tonatiuh=${this.#cookies[r]}`, ...(body ? { 'content-type': 'application/json' } : {}), ...(pin ? { 'x-pin': this.pin } : {}) }, body: body ? JSON.stringify(body) : undefined });
    const d = await x.text();
    if (!x.ok) throw new Error(`${method} ${path}: ${x.status} ${d}`);
    return d ? JSON.parse(d) : null;
  }
  /** Devices: what the printer, the cloud or the switch would do on their own. */
  async sent(path: string, body?: object | string) {
    const x = await fetch(`http://127.0.0.1:9100${path}`, { method: 'POST', body: typeof body === 'string' ? body : body ? JSON.stringify(body) : undefined });
    if (!x.ok) throw new Error(`mando ${path}: ${x.status}`);
  }
  async session(c: BrowserContext, r: Role, prefs: object = {}) {
    await c.addCookies([{ name: '__Host-tonatiuh', value: this.#cookies[r]!, domain: 'localhost', path: '/', httpOnly: true, secure: true, sameSite: 'Strict' }]);
    await c.addInitScript(() => sessionStorage.setItem('tonatiuh.intro', '1'));
    if (r !== 'wall') await this.request(r, 'PUT', '/session/preferences', { theme: 'gold', level: 'base', reduceMotion: false, language: 'es', ...prefs });
  }
  logging = () => readFileSync(path('log'), 'utf8');
  async download() {
    for (const n of ['collector', 'core', 'executor', 'devices']) await this.stop(n);
    this.#web?.closeAllConnections();
    this.#web?.close();
  }
}

/** Responses the contract foresees and the screen requests without being able to know beforehand: not errors.
 *  503 from camera discovery: not configured in the rehearsal (`unavailable`); the add screen says so and moves on.
 *  404 from the agent: the device has no agent; the «Agente» section offers to enroll one. */
export const EXPECTED = [/^503 GET \/api\/v1\/cameras\/discovered$/, /^404 GET \/api\/v1\/devices\/[0-9a-f-]+\/agent$/];
/** What the page should not have done: errors, CSP warnings and 4xx/5xx responses nobody expected. */
export interface Spy { complaints: string[]; responses: { method: string; path: string; state: number; body: string }[] }
export function spy(page: Page): Spy {
  const e: Spy = { complaints: [], responses: [] };
  // there is no gateway here: the video does not arrive, and Chromium logs each attempt
  page.on('console', (m) => { if (['error', 'warning'].includes(m.type()) && !/status of [45]\d\d|WebSocket connection to '[^']*\/video\//.test(m.text())) e.complaints.push(`${m.type()}: ${m.text()}`); });
  page.on('pageerror', (x) => e.complaints.push(`pageerror: ${x.message}`));
  page.on('response', async (r) => {
    if (r.status() < 400) return;
    const x = { method: r.request().method(), path: r.url().replace(/^https?:\/\/[^/]+/, ''), state: r.status(), body: '' };
    e.responses.push(x);
    x.body = await r.text().catch(() => '');
  });
  return e;
}

export const test = t.extend<{ spy: Spy }, { home: Home }>({
  // eslint-disable-next-line no-empty-pattern
  home: [async ({}, use) => { const c = new Home(); try { await c.raise(); await use(c); } finally { await c.download(); } }, { scope: 'worker', timeout: 150_000 }],
  spy: async ({ page }, use) => use(spy(page)),
});
export { expect } from '@playwright/test';
export const go = async (page: Page, home: Home, path: string) => { await page.goto(home.base + path); await page.locator('h1').first().waitFor(); };
