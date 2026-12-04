// Levanta los tres servicios de verdad y los aparatos de mentira, en la red aislada de ensayo/real.sh.
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { randomBytes, randomInt } from 'node:crypto';
import { appendFileSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { networkInterfaces } from 'node:os';
import type { AddressInfo } from 'node:net';
import type { Server } from 'node:http';
import { test as t, type BrowserContext, type Page } from '@playwright/test';
import { servir } from '../../herramientas/servir.mjs';

// Cada arranque en su carpeta: tras una prueba fallida Playwright empieza otra vez, con la casa limpia.
const D = mkdtempSync(`${process.env.ENSAYO}/c`);
const ruta = (n: string) => `${D}/${n}`;
const binario = (n: string) => `${process.env.ENSAYO}/bin/${n}`;
export const dormir = (ms: number) => new Promise((f) => setTimeout(f, ms));
export async function hasta(que: string, f: () => Promise<unknown>, ms = 60_000) {
  const fin = Date.now() + ms;
  let ultimo: unknown;
  while (Date.now() < fin) { try { if (await f()) return; } catch (x) { ultimo = x; } await dormir(250); }
  throw new Error(`no se logró: ${que} ${ultimo ?? ''}\n${readFileSync(ruta('log'), 'utf8').slice(-4000)}`);
}
const archivo = (n: string, v: unknown) => { writeFileSync(ruta(n), typeof v === 'string' ? v : JSON.stringify(v), { mode: 0o600 }); return ruta(n); };

export type Rol = 'admin' | 'lector' | 'pared';
export class Casa {
  base = '';
  pin = String(randomInt(10_000_000, 99_999_999));
  claves = { admin: randomBytes(12).toString('hex'), lector: randomBytes(12).toString('hex'), pared: '' };
  #galletas: Partial<Record<Rol, string>> = {};
  #procs = new Map<string, ChildProcess>();
  #web?: Server;
  #eq!: { switch: number; huella: string; serie: string; auth: string; priv: string; mac: string };

  lanzar(n: string) {
    const p = spawn(binario(n), n === 'equipos' ? [D] : ['-config', ruta(`${n}.json`)], { env: { ...process.env, ...(n === 'nucleo' ? {} : { SSL_CERT_FILE: ruta('ca.pem') }) }, stdio: ['ignore', 'pipe', 'pipe'] });
    for (const s of [p.stdout, p.stderr]) s.on('data', (d) => appendFileSync(ruta('log'), d));
    this.#procs.set(n, p);
  }
  async parar(n: string) {
    const p = this.#procs.get(n);
    this.#procs.delete(n);
    if (p && p.exitCode === null) await new Promise((f) => { p.once('exit', f); p.kill('SIGTERM'); });
  }
  /** Se muere sin avisar. */
  async matar(n: string) {
    const p = this.#procs.get(n);
    this.#procs.delete(n);
    if (p) await new Promise((f) => { p.once('exit', f); p.kill('SIGKILL'); });
  }
  #unaVez(clave: string, ...orden: string[]) {
    const r = spawnSync('python3', ['-I', '../release/pruebas/teclear.py', archivo('teclea', clave), '2', ...orden], { encoding: 'utf8' });
    if (r.status) throw new Error(`${orden[0]}: ${r.stdout}${r.stderr}`);
  }
  /** Configuración de los dos que tocan aparatos; `bambu` = sin vincular si es falso. */
  configurar(bambu: { recolector: boolean; ejecutor: boolean } = { recolector: true, ejecutor: true }) {
    const e = this.#eq, nube = { servidor: 'us.mqtt.bambulab.com:8883' }, sb = `BAMBU_UID=100001\nBAMBU_SERIE=${e.serie}\nBAMBU_TOKEN=ficha-de-ensayo\n`;
    archivo('ejecutor.json', { socket: ruta('e.sock'), llave: ruta('llave-e'), secretos: archivo('rw.env', `SW_RW_USUARIO=prueba\nSW_RW_AUTH=${e.auth}\nSW_RW_PRIV=${e.priv}\n${sb}`), pin: ruta('pin.env'), protegidos: ruta('protegidos.json'), diario: ruta('diario/acciones.jsonl'), switch: '127.0.0.1', puerto: e.switch, tftp: '127.0.0.1:69', ipPropia: '127.0.0.1', lan: ['127.0.0.0/8'], vpn: [], ...(bambu.ejecutor ? { bambu: nube } : {}) });
    archivo('recolector.json', { socket: ruta('r.sock'), llave: ruta('llave-r'), nucleo: ruta('n.sock'), almacen: ruta('camaras'), sombra: false, modem: '192.0.2.1', sondas: true, internet: true,
      secretos: archivo('ro.env', `SW_USUARIO=prueba\nSW_AUTH=${e.auth}\nSW_PRIV=${e.priv}\nEWC_USUARIO=lector\nEWC_CONTRASENA=secreto-ewc-ensayo\nMQTT_USUARIO=pc\nMQTT_CONTRASENA=x\nGITHUB_TOKEN=x\n${sb}`),
      switch: { host: '127.0.0.1', puerto: e.switch }, ewc: { url: 'https://192.0.2.3/restconf/data/', huella: e.huella }, upnp: { descripcion: 'http://192.0.2.1/d.xml' }, github: { url: 'http://127.0.0.1:9101', repos: ['org/ejemplo', 'org/roto', 'org/vacio'] },
      computadora: { broker: '127.0.0.1:1883', tema: 'pc/estado', mac: e.mac, campos: { cpu: 'cpu', ram: 'ram', disco: 'disco', encendidoH: 'encendido_h', ssh: 'sshd' } }, impresora: { ip: '192.0.2.76', url: 'http://192.0.2.76:631/ipp/print' },
      pi: { raiz: '/', disco: '/' }, go2rtc: `unix:${ruta('go2rtc.sock')}`, syslog: { escucha: '127.0.0.1:5514', carpeta: ruta('syslog') }, ...(bambu.recolector ? { bambu: nube } : {}) });
  }
  async levantar() {
    const fuera = Object.values(networkInterfaces()).flat().filter((i) => !i!.internal);
    if (fuera.length) throw new Error('esta prueba solo corre en la red aislada: npm run real');
    writeFileSync(ruta('log'), '');
    this.lanzar('equipos');
    await hasta('los aparatos', async () => existsSync(ruta('equipos.json')), 10_000);
    this.#eq = JSON.parse(readFileSync(ruta('equipos.json'), 'utf8'));
    archivo('llave-r', randomBytes(32).toString('hex'));
    archivo('llave-e', randomBytes(32).toString('hex'));
    archivo('nucleo.json', { escucha: '127.0.0.1:8080', hosts: ['localhost'], puertas: [], zona: 'Etc/GMT+6', datos: ruta('datos'), syslog: ruta('syslog'), oui: '', ancla: ruta('ancla.json'), interno: ruta('n.sock'),
      recolector: { socket: ruta('r.sock'), llave: ruta('llave-r') }, ejecutor: { socket: ruta('e.sock'), llave: ruta('llave-e') } });
    spawnSync('mkdir', ['-p', '-m', '700', ruta('diario'), ruta('syslog')]);
    this.configurar();
    const i = spawnSync(binario('nucleo'), ['-config', ruta('nucleo.json'), '-importar', '../backend/internal/importador/testdata/inventario.yaml', '-casa', '../legado/casa-panel/tools/red/casa.yaml', '-protegidos', ruta('protegidos.json')], { encoding: 'utf8' });
    if (i.status) throw new Error(i.stderr);
    this.#unaVez(this.claves.admin, binario('nucleo'), '-config', ruta('nucleo.json'), '-crear-admin', 'admin');
    this.#unaVez(this.pin, binario('ejecutor'), '-nuevo-pin', ruta('pin.env'));
    for (const n of ['ejecutor', 'nucleo', 'recolector']) this.lanzar(n);
    this.#web = servir('http://127.0.0.1:8080') as Server;
    const w = await new Promise<number>((ok) => this.#web!.listen(0, '127.0.0.1', () => ok((this.#web!.address() as AddressInfo).port)));
    this.base = `http://localhost:${w}`;
    await hasta('que conteste el núcleo', async () => (await fetch(`${this.base}/api/v1/viva`)).ok, 20_000);
    await this.entrar('admin');
    // la casa de ensayo, dada de alta por la API como lo haría el dueño
    for (const [nombre, tipo, m, o] of [['Impresora 3D de ejemplo', 'impresora3d', 0x50, {}], ['Impresora de ejemplo', 'impresora', 0x51, { vigilancia: { tipo: 'ping', puerto: null, calidad: false, seApagaAProposito: true } }], ['Computadora de ejemplo', 'computadora', 0x99, {}], ['Router de ejemplo', 'router', 0x52, {}], ['Servidor de ejemplo', 'servidor', 0x54, {}]] as const)
      await this.pedir('admin', 'POST', '/equipos', { nombre, tipo, macs: [`00:00:5e:00:53:${m.toString(16)}`], ...o });
    await this.pedir('admin', 'POST', '/ajustes/usuarios', { usuario: 'lector', nombre: 'Lector', rol: 'lector', contrasena: this.claves.lector }, true);
    this.claves.pared = (await this.pedir('admin', 'POST', '/ajustes/paredes', { nombre: 'Pared de ensayo' }, true)).llave;
    await this.entrar('lector');
    await this.entrar('pared');
    await this.lista(['impresora', 'github', 'vecinos']);
  }
  /** Cada fuente ya dio su primera lectura (las lentas, tras reiniciar el núcleo, hasta 5 min: no se esperan). */
  lista = (ademas: string[] = []) => hasta('la primera lectura', async () => { const f = new Set((await this.pedir('lector', 'GET', '/ajustes/fuentes')).filter((x: any) => x.ultimaBuena).map((x: any) => x.id)); return ['switch', 'ewc', 'sondas', 'internet', 'pi', 'camaras', 'bambu', 'computadora', ...ademas].every((x) => f.has(x)); }, 100_000);
  async entrar(r: Rol) {
    const x = await fetch(`${this.base}/api/v1/sesion${r === 'pared' ? '/pared' : ''}`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(r === 'pared' ? { llave: this.claves.pared } : { usuario: r, contrasena: this.claves[r] }) });
    if (!x.ok) throw new Error(`entrar ${r}: ${x.status} ${await x.text()}`);
    this.#galletas[r] = /__Host-tonatiuh=([^;]+)/.exec(x.headers.get('set-cookie')!)![1];
  }
  async pedir(r: Rol, metodo: string, camino: string, cuerpo?: unknown, pin = false): Promise<any> {
    const x = await fetch(`${this.base}/api/v1${camino}`, { method: metodo, headers: { cookie: `__Host-tonatiuh=${this.#galletas[r]}`, ...(cuerpo ? { 'content-type': 'application/json' } : {}), ...(pin ? { 'x-pin': this.pin } : {}) }, body: cuerpo ? JSON.stringify(cuerpo) : undefined });
    const d = await x.text();
    if (!x.ok) throw new Error(`${metodo} ${camino}: ${x.status} ${d}`);
    return d ? JSON.parse(d) : null;
  }
  /** Aparatos: lo que la impresora, la nube o el switch harían solos. */
  async mando(camino: string, cuerpo?: object | string) {
    const x = await fetch(`http://127.0.0.1:9100${camino}`, { method: 'POST', body: typeof cuerpo === 'string' ? cuerpo : cuerpo ? JSON.stringify(cuerpo) : undefined });
    if (!x.ok) throw new Error(`mando ${camino}: ${x.status}`);
  }
  async sesion(c: BrowserContext, r: Rol, prefs: object = {}) {
    await c.addCookies([{ name: '__Host-tonatiuh', value: this.#galletas[r]!, domain: 'localhost', path: '/', httpOnly: true, secure: true, sameSite: 'Strict' }]);
    await c.addInitScript(() => sessionStorage.setItem('tonatiuh.entrada', '1'));
    if (r !== 'pared') await this.pedir(r, 'PUT', '/sesion/preferencias', { tema: 'oro', nivel: 'base', reducirMovimiento: false, ...prefs });
  }
  registro = () => readFileSync(ruta('log'), 'utf8');
  async bajar() {
    for (const n of ['recolector', 'nucleo', 'ejecutor', 'equipos']) await this.parar(n);
    this.#web?.closeAllConnections();
    this.#web?.close();
  }
}

/** Respuestas que el contrato prevé y la pantalla pide sin poder saberlo antes: no son errores.
 *  503 de descubrir cámaras: no está configurado en el ensayo (`no_disponible`); la pantalla de alta lo dice y sigue.
 *  404 del agente: el equipo no tiene agente; la sección «Agente» ofrece darlo de alta. */
export const PREVISTAS = [/^503 GET \/api\/v1\/camaras\/descubiertas$/, /^404 GET \/api\/v1\/equipos\/[0-9a-f-]+\/agente$/];
/** Lo que la página no debió hacer: errores, avisos de CSP y respuestas 4xx/5xx que nadie esperaba. */
export interface Espia { quejas: string[]; respuestas: { metodo: string; ruta: string; estado: number; cuerpo: string }[] }
export function espiar(page: Page): Espia {
  const e: Espia = { quejas: [], respuestas: [] };
  // aquí no hay puerta: el video no llega, y Chromium anota cada intento
  page.on('console', (m) => { if (['error', 'warning'].includes(m.type()) && !/status of [45]\d\d|WebSocket connection to '[^']*\/video\//.test(m.text())) e.quejas.push(`${m.type()}: ${m.text()}`); });
  page.on('pageerror', (x) => e.quejas.push(`pageerror: ${x.message}`));
  page.on('response', async (r) => {
    if (r.status() < 400) return;
    const x = { metodo: r.request().method(), ruta: r.url().replace(/^https?:\/\/[^/]+/, ''), estado: r.status(), cuerpo: '' };
    e.respuestas.push(x);
    x.cuerpo = await r.text().catch(() => '');
  });
  return e;
}

export const test = t.extend<{ espia: Espia }, { casa: Casa }>({
  // eslint-disable-next-line no-empty-pattern
  casa: [async ({}, use) => { const c = new Casa(); try { await c.levantar(); await use(c); } finally { await c.bajar(); } }, { scope: 'worker', timeout: 150_000 }],
  espia: async ({ page }, use) => use(espiar(page)),
});
export { expect } from '@playwright/test';
export const ir = async (page: Page, casa: Casa, camino: string) => { await page.goto(casa.base + camino); await page.locator('h1').first().waitFor(); };
