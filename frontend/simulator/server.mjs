// A stateful simulated API with an invented house richer than the examples. Follows the contract: paths, roles and PINs come from openapi.yaml;
// whatever is not here answers with the contract's example. Test PIN: any of 4+ digits, except 9999 (wrong) and 8888 (locked).
import { createHash, randomUUID, randomBytes } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { fileURLToPath } from 'node:url';
import Ajv from 'ajv';
import formats from 'ajv-formats';
import YAML from 'yaml';
import * as D from './data.mjs';
import { differences } from './differences.mjs';
import { build } from '../src/lib/home/layout.ts';
import { layout } from './home.mjs';

const REPO = fileURLToPath(new URL('../../', import.meta.url));
const api = YAML.parse(readFileSync(`${REPO}contract/openapi.yaml`, 'utf8'));
const example = (n) => JSON.parse(readFileSync(`${REPO}contract/examples/${n}.json`, 'utf8'));
const fixed = (r) => r.split('/').filter((x) => x.startsWith('{')).length;
export const ops = Object.entries(api.paths).flatMap(([path, p]) => Object.entries(p).filter(([m]) => m !== 'parameters').map(([m, or]) => ({ path, m: m.toUpperCase(), ...or, re: new RegExp(`^${path.replace(/\{([^}]+)\}/g, '(?<$1>[^/]+)')}$`) }))).sort((a, b) => fixed(a.path) - fixed(b.path));

// Like the core: from connectors.yaml, what «Add device» asks for; installation settings (paths, go2rtc, syslog.listen) are left out.
const IS_TEXTS = Object.fromEntries(Object.entries(YAML.parse(readFileSync(`${REPO}contract/texts/en.yaml`, 'utf8'))).map(([k, t]) => [k, { text: t }])); // the core speaks English
const withLabel = (name, key) => ({ label: IS_TEXTS[key]?.text ?? name, ...(IS_TEXTS[key] ? { texts: { label: { key, data: {} } } } : {}) });
const CONNECTORS = YAML.parse(readFileSync(`${REPO}contract/connectors.yaml`, 'utf8')).connectors, FACTORY = ['discovery', 'host', 'probes', 'internet', 'speed'];
// Like the core: a list field's elements, with labels from connector.field.<field>.<name> and connector.secret.<name without {KEY}_>.
const RESERVED_KEYS = YAML.parse(readFileSync(`${REPO}contract/connectors.yaml`, 'utf8')).reservedKeys;
const items = (field, it) => ({ fields: it.fields.map((f) => ({ ...f, ...(f.type === 'key' ? { reserved: RESERVED_KEYS } : {}), ...withLabel(f.name, `connector.field.${field.toLowerCase().replaceAll('.', '_')}.${f.name}`), optional: !!f.optional })), secrets: it.secrets.map((x) => ({ ...x, ...withLabel(x.name, `connector.secret.${x.name.replace('{KEY}_', '').toLowerCase()}`) })) });
const WITH_TYPES = Object.entries(CONNECTORS).map(([id, c]) => ({
  id, version: c.version, sources: c.sources, recognizes: (c.recognizes ?? []).map(({ brand, model }) => ({ brand, model })), factoryDefault: FACTORY.includes(id), reachesInternet: id === 'speed',
  fields: Object.entries(c.configuration?.collector ?? {}).filter(([n, t]) => !t.startsWith('path') && n !== 'go2rtc' && n !== 'syslog.listen').map(([name, t]) => ({ name, ...withLabel(name, `connector.field.${name.toLowerCase().replaceAll('.', '_')}`), type: t.replace('?', ''), optional: t.endsWith('?'), ...(c.items?.[name] ? { items: items(name, c.items[name]) } : {}) })),
  secrets: (c.secrets?.collector ?? []).map((s) => ({ name: s.replace('?', ''), ...withLabel(s.replace('?', ''), `connector.secret.${s.replace('?', '').toLowerCase()}`), optional: s.endsWith('?') })), limit: c.limit, unknowns: c.unknowns ?? [],
}));
/** Like the core: only PNG, JPEG or SVG up to 2 MB; the type is read from the bytes, not from what the file claims. */
const imageType = (x) => (x[0] === 0x89 && x.toString('latin1', 1, 4) === 'PNG' ? 'image/png' : x[0] === 0xff && x[1] === 0xd8 ? 'image/jpeg' : /^\s*(<\?xml[^>]*>\s*)?<svg[\s>]/.test(x.toString('utf8', 0, 512)) ? 'image/svg+xml' : null);
const blockChecks = (id, b) => {
  const t = WITH_TYPES.find((x) => x.id === id) ?? not(404, 'not_found', 'Ese conector no existe');
  const spare = Object.keys(b.fields).find((k) => !t.fields.some((c) => c.name === k));
  if (spare) not(400, 'field', `${spare} no es válido`, { field: spare }, { message: { key: 'error.connector.field', data: { field: spare } } });
  const missing = t.fields.find((c) => !c.optional && !(c.name in b.fields));
  if (missing) not(400, 'field', `${missing.name} no es válido`, { field: missing.name }, { message: { key: 'error.connector.field', data: { field: missing.name } } });
  return t;
};
// Like the core: the supported-device catalog in file order; a phase-B connector not compiled in yet is not available.
const CATALOG = YAML.parse(readFileSync(`${REPO}contract/devices.yaml`, 'utf8'));
const DEVICES = Object.entries(CATALOG.devices).map(([id, d]) => ({ id, brand: d.brand, family: d.family, models: d.models, connector: d.connector, available: !CATALOG.upcoming.includes(d.connector), ...(d.verified ? { verified: d.verified } : {}), guide: d.guide, sees: d.sees, misses: d.misses, steps: d.steps,
  texts: { family: { key: `device.${id}.family`, data: {} }, ...(d.brand === 'any' ? { brand: { key: 'device.brand.any', data: {} } } : {}), ...Object.fromEntries(['sees', 'misses', 'steps'].flatMap((k) => d[k].map((_, i) => [`${k}.${i}`, { key: `device.${id}.${k}.${i}`, data: {} }]))) } }));
const LAYOUT = layout(fileURLToPath(new URL('./example-home.yaml', import.meta.url))), HOME = build(LAYOUT);
class Failure extends Error { constructor(c, code, message, detail, texts) { super(message); Object.assign(this, { c, code, detail, texts }); } }
const not = (c, code, m, d, texts) => { throw new Failure(c, code, m, d, texts); };

// Like the core: the body is validated against the contract before touching anything.
const ajv = new Ajv({ strict: false, allErrors: true });
formats(ajv);
const schema = (x) => { if (Array.isArray(x)) return x.map(schema); if (!x || typeof x !== 'object') return x; if (x.$ref) return schema(x.$ref.slice(2).split('/').reduce((or, k) => or[k], api)); const r = Object.fromEntries(Object.entries(x).filter(([k]) => k !== 'nullable' && k !== 'example').map(([k, v]) => [k, schema(v)])); return x.nullable ? { anyOf: [r, { type: 'null' }] } : r; };
const validates = new Map(ops.filter((or) => or.requestBody?.content?.['application/json']).map((or) => [or.operationId, ajv.compile(schema(or.requestBody.content['application/json'].schema))]));
// backend/internal/inventory/types.go
export const TYPES = ['internet', 'modem', 'switch', 'controller', 'ap', 'router', 'camera', 'dvr', 'server', 'computer', 'laptop', 'phone', 'tablet', 'tv', 'speaker', 'printer', 'printer3d', 'washer', 'plug', 'console', 'iot', 'other'];
const RULES = ['online', 'internet', 'switch', 'cameras', 'computer', 'printer', 'fixed'];
function review(n) {
  if ('type' in n && !TYPES.includes(n.type)) not(400, 'type', `Tipo desconocido: ${n.type}`);
  if (n.icon && !TYPES.includes(n.icon)) not(400, 'icon', `Icono desconocido: ${n.icon}`);
  if (n.networkRole?.rule && !RULES.includes(n.networkRole.rule)) not(400, 'rule', 'Regla desconocida');
  for (const f of n.streams ?? []) if ((f.type === 'dahua') !== (f.channel != null) || (f.channel != null && (f.channel < 1 || f.channel > 32))) not(400, 'streams', 'Flujo inválido: tapo sin canal, o dahua con canal del 1 al 32');
  if ((n.streams?.length ?? 0) > 16) not(400, 'streams', 'Hasta 16 flujos por equipo');
}

export function create() {
  const e = structuredClone({ devices: D.devices, links: D.links, diagram: D.diagram, ports: D.ports, listPending: D.listPending, backups: D.backups, revisions: D.revisions });
  const actions = new Map(), prefs = new Map(), sessions = new Map(), listeners = new Set(), queue = [];
  let release = false, n = 0, available = example('about').available, imported = 0, largeBefore = false, silence = false, lasts = 1200, taskLasts = 120, fail = {}, badTask = null; const tasks = new Map(); // fail: operation → [status, code, message]
  const burst = (i) => [['traffic', { when: new Date().toISOString(), ports: D.ports.map((p) => ({ port: p.port, inBps: i * 1000, outBps: i * 500 })) }], ['state', { device: D.uid(12 + (i % 8)), state: i % 3 ? 'ok' : 'down', since: new Date().toISOString() }], ['wifi', { when: new Date(Date.now() + i).toISOString(), type: 'roaming', object: 'iPad', device: D.uid(24), from: 'AP Norte', to: 'AP Sur' }], ['port', { when: new Date().toISOString(), type: 'port', object: 'Gi0/7', device: null, from: 'up', to: 'down' }], ['summary', D.summary()]][i % 5];
  const users = [{ id: D.uid(401), user: 'admin', name: 'Administrador', role: 'admin', active: true, lastLogin: D.ago(4) }, { id: D.uid(402), user: 'lector', name: 'Lectora', role: 'viewer', active: true, lastLogin: D.ago(96) }];
  const walls = [{ id: D.uid(501), name: 'Pantalla de la sala', language: 'es', created: D.ago(90000), last: D.ago(2) }];
  const open = [{ id: D.uid(601), user: 'admin', since: '192.0.2.60', device: 'Chromium en Linux', start: D.ago(4), last: D.ago(0), current: true }, { id: D.uid(602), user: 'lector', since: '192.0.2.34', device: 'Safari en iPad', start: D.ago(96), last: D.ago(1), current: false }];
  // Tests send events through /__sim; a page that is still opening its live connection would miss them (audit: tests that depend on a race). A new connection gets the ones from the last 2 s.
  const recent = [];
  const emit = (event, data) => { const id = ++n; const t = `id: ${id}\nevent: ${event}\ndata: ${JSON.stringify(data)}\n\n`; queue.push([id, t]); if (queue.length > 200) queue.shift(); for (const or of listeners) or.write(t); return id; };
  const LASTS = { bounce: 65, save: 60, cable_test: 30, poe_restart: 5, on: 8 };
  const STEPS = { off: ['turningOff'], on: ['turningOn', 'waiting_for_link'], bounce: ['turningOff', 'waiting', 'turningOn', 'waiting_for_link'], poe_restart: ['turningOff', 'waiting', 'turningOn'], poe_off: ['turningOff'], poe_on: ['turningOn'], cable_test: ['measuring'], save: ['saving'] };
  const summary = () => ({ ...D.summary(), action: [...actions.values()].find((a) => a.phase === 'in_progress') ?? null, plan: [...plans.values()].find((a) => a.phase === 'in_progress') ?? null, tasks: [...tasks.values()] });
  // Like the core's tasks.Logging: notifies on start, on each step change and on finish; in memory only.
  const task = async (cssClass, device, name, who, run, says) => {
    const x = { id: randomUUID(), task: cssClass, device, name, phase: 'in_progress', before: null, after: null, detail: '', start: new Date().toISOString(), end: null, durationS: cssClass === 'light' ? 10 : 30, ...(cssClass === 'light' ? {} : { step: 'reading' }), who };
    tasks.set(x.id, x); emit('task', x);
    await new Promise((ok) => setTimeout(ok, taskLasts).unref());
    tasks.delete(x.id);
    delete x.step;
    const end = (phase, d) => emit('task', { ...x, phase, detail: d.text, texts: { detail: { key: d.key, data: d.data ?? {} } }, end: new Date().toISOString() });
    if (badTask) { end('failed', { text: badTask, key: 'tarea.failed', data: { reason: badTask } }); not(502, 'not_responding', badTask); }
    const r = run();
    end('done', says(r));
    return r;
  };
  const wifiBlock = { state: 'ready', remain: 4, review: false, name: null, never: false }, blocked = D.blocked(), changesB = [];
  const BLOCK_REASON = { not_configured: ['Bloquear en el Wi-Fi no está configurado en el ejecutor', 'error.block.not_configured'], not_answering: ['El controlador Wi-Fi no contesta', 'error.controller.not_answering'], fingerprint: ['La huella SSH del controlador no es la guardada: no se le manda nada', 'error.controller.fingerprint'], key: ['El controlador no aceptó la llave de Tonatiuh', 'error.controller.key'], reject: ['El controlador rechazó la orden', 'error.controller.rejects'], unreadable: ['El controlador contestó algo que Tonatiuh no reconoce', 'error.controller.unreadable'] };
  const BLOCK_NOTICES = [['Nunca se guarda en el controlador: si se reinicia, puede perderse', 'block.warning.restart'], ['No alcanza a lo que entra por Router TP-Link', 'block.warning.others', { names: ['Router TP-Link'] }], ['Un aparato que cambia de MAC puede volver a entrar con otra', 'block.warning.rotating_mac']];
  const macB = (m) => { const c = D.clients.find((x) => x.mac === m), x = e.devices.find((y) => y.interfaces.some((i) => i.mac === m)), b = blocked.find((y) => y.mac === m); if (!c && !x && !b) not(404, 'not_seen', `${m} no se ha visto en el Wi-Fi`); return { name: x?.name ?? c?.name ?? b?.name ?? null, device: x?.id ?? null, privateMac: x?.interfaces.find((i) => i.mac === m)?.privateMac ?? true, where: c?.ap ?? x?.interfaces.find((i) => i.mac === m)?.where ?? null }; };
  const byWhereB = (m) => { const d = macB(m).where; return { entersVia: !d ? 'unknown' : d.startsWith('AP') ? 'controller' : 'cable', via: d }; };
  const noticesB = (m) => [['Nunca se guarda en el controlador: si se reinicia, puede perderse', 'block.warning.restart'], ['No alcanza a lo que entra por Router TP-Link', 'block.warning.others', { names: ['Router TP-Link'] }], ...(macB(m).privateMac ? [['Un aparato que cambia de MAC puede volver a entrar con otra', 'block.warning.rotating_mac']] : []), ...(byWhereB(m).entersVia === 'cable' ? [[`Ahora entra por ${macB(m).where}: bloquearlo no lo saca de ahí`, 'block.warning.unreachable', { via: macB(m).where }]] : [])];
  const noB = (m) => { const q = macB(m), i = D.untouchables.find((x) => x.mac === m), t = e.devices.find((x) => x.id === q.device)?.type; return wifiBlock.state !== 'ready' ? BLOCK_REASON[wifiBlock.state] : i ? [`«${i.name}» (${m}) es intocable: no se bloquea`, 'error.block.untouchable', { mac: m, name: i.name }] : ['modem', 'switch', 'ap', 'router', 'controller'].includes(t) ? [`«${q.name}» es parte de la red: no se bloquea`, 'error.block.network', { name: q.name }] : blocked.some((x) => x.mac === m) ? [`${m} ya está bloqueada`, 'error.block.already', { mac: m }] : null; };
  const panels = new Map();
  const panelsMy = (sess) => { const u = sess?.user ?? 'admin'; if (!panels.has(u)) panels.set(u, { panels: [], opens: null, max: { panels: 12, pieces: 24, bytes: 65536 } }); return panels.get(u); };
  const piecesChecks = (l) => { const ids = new Set(); for (const x of l) { if (ids.has(x.id)) not(400, 'repeated', `Hay dos piezas ${x.id}`); ids.add(x.id); const DE = { cameras: ['cameras'], states: ['devices'], number: ['metric'], chart: ['metric', 'hours'], port: ['port'], floorPlan: ['floor'], presence: ['people'] }[x.type] ?? [], ASKS = { cameras: ['cameras'], number: ['metric'], chart: ['metric', 'hours'], port: ['port'] }[x.type] ?? []; if (['cameras'].some((k) => new Set(x[k]).size !== (x[k]?.length ?? 0)) || ASKS.some((k) => x[k] === undefined || (Array.isArray(x[k]) && !x[k].length)) || Object.keys(x).some((k) => !['id', 'type', 'width', 'height', 'title', ...DE].includes(k))) not(400, 'piece', `A la pieza ${x.id} le falta o le sobra algo`); } };
  const TIMEZONE = 'UTC', scheduledChanges = D.scheduledChanges();
  // 1.17: the TP-Link. Its clients appear with the `tplink` flag in /__sim; its source, `tplinkSource`: 'ok', 'busy' or 'blocked'.
  let tplinkSim = false, tplinkSource = 'ok', ewcNoData = false, nearConnector = false; // 1.21: nearConnector adds the limit_near_connector finding // 1.17: with no EWC data, the list has only the TP-Link's (or 503 if it has none either)
  const TPLINK = [
    { mac: '00:00:5e:00:53:a1', name: 'Portátil invitada', ip: '192.0.2.150', band: '5 GHz', mbps: 574, wired: false, guest: true, downloadBps: 2400000, uploadBps: 310000 },
    { mac: '00:00:5e:00:53:a2', name: 'Impresora de visita', ip: '192.0.2.151', band: null, mbps: 0.5, wired: true, guest: false, downloadBps: 12000, uploadBps: 3000 },
  ];
  const noWallIp = (l, sess) => (sess?.role === 'wall' ? l.map((c) => ({ ...c, ip: null })) : l); // 1.17 review
  const SSID_TPLINK = { '2.4 GHz': 'MiRed', '5 GHz': 'MiRed' }; // 1.19: from its Wi-Fi configuration, per band (the password never leaves)
  const fromTplink = (t) => ({ mac: t.mac, device: null, name: t.name, ip: t.ip, ap: 'TP-Link', ssid: t.band ? SSID_TPLINK[t.band] : null, band: t.band, channel: null, rssi: null, snr: null, mbps: t.mbps, since: D.ago(50), quality: null, via: 'tplink', blockable: false });
  const TPLINK_SOURCE = {
    ok: () => ({ id: 'tplink', state: 'ok', lastGood: D.ago(2), error: null, intervalS: 900 }),
    busy: () => ({ id: 'tplink', state: 'warning', lastGood: D.ago(12), error: 'Hay otra sesión de administrador abierta en el TP-Link: no se expulsa; se reintenta en la siguiente vuelta', intervalS: 900, texts: { error: { key: 'tplink.busy', data: {} } } }),
    ownSession: () => ({ id: 'tplink', state: 'warning', lastGood: D.ago(20), error: 'La sesión anterior de Tonatiuh en el TP-Link no se cerró: no se abre otra hasta que el aparato la caduque', intervalS: 900, texts: { error: { key: 'tplink.own_session', data: {} } } }),
    rejection: () => ({ id: 'tplink', state: 'down', lastGood: D.ago(60), error: 'El TP-Link rechazó la entrada (la contraseña o el protocolo): no se reintenta hasta que cambien los secretos', intervalS: 900, texts: { error: { key: 'tplink.rejection', data: {} } } }), // 1.18: the 403 on login
    password: () => ({ id: 'tplink', state: 'down', lastGood: D.ago(90), error: 'El TP-Link no aceptó el usuario o la contraseña: no se reintenta hasta que cambien los secretos', intervalS: 900, texts: { error: { key: 'tplink.password', data: {} } } }),
    blocked: () => ({ id: 'tplink', state: 'down', lastGood: D.ago(40), error: 'El TP-Link bloqueó la entrada por demasiados intentos (2 h): no se reintenta hasta que pase', intervalS: 900, texts: { error: { key: 'tplink.blocked', data: {} } } }),
  };
  // Quality 1.17: fixed thresholds and the worse one wins; with only one, that one.
  const levelOf = (v, good, regular) => (v == null ? null : v >= good ? 'good' : v >= regular ? 'regular' : 'bad');
  const worst = (a, b) => ['bad', 'regular', 'good'].find((x) => x === a || x === b) ?? null;
  const detail = (m, hours, wall) => {
    const c = D.clients.find((x) => x.mac === m), t = tplinkSim ? TPLINK.find((x) => x.mac === m) : null, devx = e.devices.find((x) => x.interfaces.some((i) => i.mac === m));
    if (!c && !t && !devx) not(404, 'not_found', 'No se ha visto esa MAC'); // error.wifi.no_visto
    const end = Date.now(), ini = end - hours * 36e5, iso = (x) => new Date(x).toISOString(), less = (v, d) => (v == null ? null : v - d);
    const r = levelOf(c?.rssi, -67, -75), sn = levelOf(c?.snr, 25, 15), other = c && (c.ap === 'AP Sur' ? 'AP Norte' : 'AP Sur');
    const now = !c && t ? { ssid: t.band ? SSID_TPLINK[t.band] : null, ap: 'TP-Link', band: t.band, channel: null, rssi: null, snr: null, mbps: t.mbps, ip: wall ? null : t.ip, connectedSince: D.ago(50), protocol: null, streams: null, vlan: null, authentication: null, quality: { level: null, byRssi: null, bySnr: null } } : c ? { ssid: c.ssid, ap: c.ap, band: c.band, channel: c.channel, rssi: c.rssi, snr: c.snr, mbps: c.mbps, ip: wall ? null : c.ip, connectedSince: c.since, protocol: c.band === '5 GHz' ? '802.11ax' : c.band ? '802.11n' : null, streams: c.band === '5 GHz' ? 2 : c.band ? 1 : null, vlan: wall ? null : 10, authentication: wall ? null : 'WPA2-PSK', quality: { level: worst(r, sn), byRssi: r, bySnr: sn } } : null;
    const history = wall || !c ? null : {
      since: iso(ini), until: iso(end), apChanges: [{ when: iso(end - 5 * 36e5), from: other, to: c.ap }], disconnections: [{ since: iso(end - 9 * 36e5), until: iso(end - 9 * 36e5 + 20 * 6e4) }], gaps: [{ since: iso(end - 14 * 36e5), until: iso(end - 13 * 36e5) }],
      signal: c.rssi == null ? [] : [{ since: iso(ini), until: iso(end - 14 * 36e5), ap: other, rssi: less(c.rssi, 8), snr: less(c.snr, 6) }, { since: iso(end - 13 * 36e5), until: iso(end - 5 * 36e5), ap: other, rssi: less(c.rssi, 5), snr: less(c.snr, 4) }, { since: iso(end - 5 * 36e5), until: iso(end), ap: c.ap, rssi: c.rssi, snr: c.snr }],
    };
    const tplink = t ? { ip: wall ? null : t.ip, name: t.name, band: t.band, wired: t.wired, guest: t.guest, rssi: null, note: 'El TP-Link no da la señal', downloadBps: t.downloadBps, uploadBps: t.uploadBps, read: D.ago(3), texts: { note: { key: 'tplink.no_signal', data: {} } } } : null;
    const where = devx?.interfaces.find((i) => i.mac === m)?.where ?? '';
    return { mac: m, device: c?.device ?? devx?.id ?? null, name: c?.name ?? devx?.name ?? t?.name ?? null, connection: c ? 'wifi' : t ? 'tplink' : where.startsWith('Gi') ? 'cable' : 'none', blockable: !!c, now, tplink, history };
  };
  // Next runs, as the core gives them: in the house's time zone (no daylight saving: −6).
  const hourSimulates = (x, c) => {
    const DAY = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'], now = Date.now(), next = [];
    if (c.type === 'once') { const t = Date.parse(`${c.date}T${c.hour}:00Z`); if (t > now) next.push(new Date(t).toISOString()); }
    else for (let d = 0; d < 40 && next.length < 5; d++) { const day = new Date(now + d * 864e5), t = Date.parse(`${day.toISOString().slice(0, 10)}T${c.hour}:00Z`); if (t > now && (c.days ?? []).includes(DAY[day.getUTCDay()])) next.push(new Date(t).toISOString()); }
    const not_ = x.protected?.blocks.length || ['Gi0/8', 'Gi0/2'].includes(x.port) ? `En ${x.port} no se programa nada: está protegido` : null;
    return { next, warning: not_ ? null : warningOf(x), whyNot: not_ };
  };
  // Cameras: the last WS-Discovery answers; searching again, at most once a minute.
  const viewsCameras = () => ({ when: D.ago(30), data: [{ ip: '192.0.2.40', mac: '00:00:5e:00:53:40', port: 80, name: 'Camara patio', hardware: 'IPC-EJEMPLO', device: null, seen: D.ago(30) }, { ip: '192.0.2.24', mac: D.mac(14), port: 80, name: 'Cámara Entrada', hardware: 'EJ-CAM2', device: D.uid(14), seen: D.ago(30) }] });
  let discovered = viewsCameras(), lastSearch = 0;
  // Agents: one already publishes to the server; the password is only shown on creation and rotation, and is not stored here.
  const topicOf = (u) => `tonatiuh/agent/${u}/state`, userOf = (id) => `agente-${id.replaceAll('-', '')}`; // 1.20: the whole id, 32 digits
  const agents = new Map([[D.uid(7), { user: userOf(D.uid(7)), topic: topicOf(userOf(D.uid(7))), created: D.ago(60 * 24 * 20), rotated: null, last: D.ago(1), dropped: 3, broker: 'applied' }]]);
  // Broker acknowledgement (1.14 review): new ones stay pending until `broker: 'applied'` in /__sim, which also removes the revoked ones.
  const acknowledge = () => { for (const [k, a] of agents) { if (a.revoked) agents.delete(k); else a.broker = 'applied'; } };
  const withKey = (a) => ({ user: a.user, password: randomBytes(30).toString('base64url'), topic: a.topic, port: 8883, broker: a.broker });
  const NO_TEST = { vendor: null, model: null, version: null, serial: null, profiles: [], chosen: null };
  const plans = new Map(), pasted = new Set(), audits = D.audit(), basement = structuredClone(D.basementPorts);
  let switches = false, readsBasement = false, noCdpBasement = false, noControllers = false, routerSource = false; // routerSource: a router connector's source, down, in Health
  // 0.1: first run (one-time code ABCD2345; 5 failures lock it) and the host, Raspberry or not. With `firstRun` in /__sim it stays pending.
  const firstRun = { pending: false, faults: 0, token: null }; let host = { isRaspberryPi: true };
  // 0.2: «Add device». The types come from connectors.yaml as in the core; the blocks, in memory. With `badTest` in /__sim the test fails with that text; `testLasts`, how long it takes.
  const blocks = new Map([['ipp', { id: 'ipp', fields: { 'printer.url': 'http://192.0.2.76:631/ipp/print' }, secrets: {}, changed: D.ago(60 * 24 * 3), who: 'admin', reload: { state: 'up_to_date', changed: D.ago(60 * 24 * 3), armed: D.ago(60 * 24 * 3), error: null } }], ['cisco-ios', { id: 'cisco-ios', fields: { 'switch.host': '192.0.2.12' }, secrets: { SW_USER: true, SW_AUTH: true, SW_PRIV: true }, changed: D.ago(60 * 24 * 9), who: 'admin', reload: { state: 'up_to_date', changed: D.ago(60 * 24 * 9), armed: D.ago(60 * 24 * 9), error: null } }]]);
  let badTest = null, testLasts = 400, testing = false;
  // 0.2: «Wall» with each house's floor plan. The geometry belongs to this instance (importing changes it); backgrounds, per floor, in memory. `noFloorPlan` in /__sim: a house with no floors.
  const home = { layout: LAYOUT, built: HOME }, backgrounds = new Map(), measures = new Map(); // measures: floor → [widthCm, depthCm], for floors made from scratch
  const setBackground = (floor, x) => {
    if (!home.layout.floors.some((p) => p.id === floor)) not(404, 'not_found', 'Ese piso no existe', undefined, { message: { key: 'error.floor_plan.floor', data: {} } });
    if (x.length > 2097152) not(400, 'background_too_large', 'La imagen pasa de 2 MB', undefined, { message: { key: 'error.floor_plan.background_too_large', data: {} } });
    const type = x.length ? imageType(x) : null;
    if (!type) not(400, 'type_background', 'Solo PNG, JPEG o SVG', undefined, { message: { key: 'error.floor_plan.background_type', data: {} } });
    const png = type === 'image/png' && x.length > 24, meta = { type, bytes: x.length, width: png ? x.readUInt32BE(16) : null, height: png ? x.readUInt32BE(20) : null, changed: new Date().toISOString() };
    backgrounds.set(floor, { meta, bytes: x });
    return meta;
  };
  /** The lot covers the largest floor (and whatever rooms there are). */
  const withLot = (floors) => ({ lot: [Math.max(100, ...floors.map((x) => measures.get(x.id)?.[0] ?? home.layout.lot[0] ?? 0)), Math.max(100, ...floors.map((x) => measures.get(x.id)?.[1] ?? home.layout.lot[1] ?? 0))], floors });
  const setLayout = (m) => { home.layout = m; home.built = build(m); for (const k of backgrounds.keys()) if (!m.floors.some((p) => p.id === k)) backgrounds.delete(k); }; // contract 1.12: with `switches` in /__sim there is a second switch, «sotano»; with `readsBasement`, it is read-only
  const ONLY = (c) => [`En «${c}» por ahora no hay planes de puerto: solo en el principal`, { key: 'error.switch.actions_only', data: { key: c } }];
  const READS = ['Este switch solo se lee: el ejecutor no lo tiene configurado para escribir', { key: 'action.why_not.no_write_access', data: {} }];
  const NO_CDP = ['No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch', { key: 'action.why_not.no_cdp', data: {} }];
  let badPlan = false, noLive = false;
  const portOf = (n) => e.ports.find((y) => y.port === decodeURIComponent(n)) ?? not(404, 'not_found', 'Ese puerto no existe');
  const forbidden = (x) => (['Gi0/8', 'Gi0/2'].includes(x.port) ? 'En este puerto no se aplican plantillas' : null);
  const block = (port, l) => (l.length ? ['configure terminal', `interface GigabitEthernet${port.slice(2)}`, ...l, 'end'] : []);
  const simulates = (x, id, description, vlan, now) => {
    const remove = { 'switchport mode access': 'no switchport mode', 'switchport nonegotiate': 'no switchport nonegotiate', 'storm-control broadcast level 5.00': 'no storm-control broadcast level', 'spanning-tree portfast edge': 'no spanning-tree portfast edge', 'spanning-tree bpduguard enable': 'no spanning-tree bpduguard', 'power inline static': 'power inline auto' };
    const R = (rid, doneBy, what, command, before, state, reason = null) => ({ id: rid, doneBy, what, command, before, after: command, state, reason, texts: { what: { key: `template.line.${rid}`, data: {} }, ...(reason ? { reason: { key: 'port_plan.reason.inherited', data: {} } } : {}) } });
    const M = (rid, what, command) => R(rid, 'manual', what, command, null, pasted.has(rid) ? 'already_set' : 'change');
    const des = R('description', 'tonatiuh', 'Descripción', `description ${description}`, x.description ? `description ${x.description}` : null, x.description === description ? 'already_set' : 'change');
    const pc = id === 'pc', noPoe = !x.poe || x.poe.state === 'off';
    const lines = pc ? [des, pasted.has('mode') ? R('mode', 'manual', 'Modo de acceso', 'switchport mode access', null, 'already_set') : R('mode', 'manual', 'Modo de acceso', 'switchport mode access', null, 'unknown', 'Puede venir de una regla general o de una plantilla del propio switch'), R('vlan', 'tonatiuh', 'VLAN', `switchport access vlan ${vlan}`, `switchport access vlan ${x.vlan}`, x.vlan === vlan ? 'already_set' : 'change'), M('negotiate', 'No negociar troncal', 'switchport nonegotiate'), R('poe', 'tonatiuh', 'Energía (PoE)', 'power inline never', noPoe ? 'power inline never' : null, noPoe ? 'already_set' : 'change'), M('storm', 'Freno a tormentas de difusión', 'storm-control broadcast level 5.00'), M('portfast', 'Red al conectarse (portfast)', 'spanning-tree portfast edge'), M('bpduguard', 'Protección contra lazos (bpduguard)', 'spanning-tree bpduguard enable'), R('on', 'tonatiuh', 'Prender el puerto', 'no shutdown', x.state === 'off' ? 'shutdown' : null, x.state === 'off' ? 'change' : 'already_set')]
      : [des, M('poe', 'Energía (PoE)', 'power inline static'), M('storm', 'Freno a tormentas de difusión', 'storm-control broadcast level 5.00'), M('portfast', 'Red al conectarse (portfast)', 'spanning-tree portfast edge')];
    const missing = lines.filter((r) => r.doneBy === 'manual' && r.state !== 'already_set').map((r) => r.command), cuts = lines.some((r) => r.id === 'poe' && r.state !== 'already_set');
    const notices = [...(now ? [] : [['La configuración es de hace 4 días: puede no ser la de ahora', 'old', { n: 4 }]]), ...(cuts ? [['Puede cortarle la energía a lo que está conectado: en este switch no se sabe', 'power', {}]] : []), ...(x.neighbor ? [[`Ahí está ${x.neighbor.name}: se espera hasta 300 s a que vuelva; si no, se regresa todo`, 'neighbor', { neighbor: x.neighbor.name, n: 300 }]] : [['No hay nada conectado: solo se comprueba lo escrito', 'no_neighbor', {}]]), ['No se guarda en el switch: guardar es aparte', 'unsaved', {}]];
    if (lines.every((r) => r.state === 'already_set')) notices.length = 0;
    const fingerprint = Buffer.from(JSON.stringify([x.port, id, description, vlan, x.description, x.vlan, x.state, x.poe?.state])).toString('base64').slice(-60);
    return { port: x.port, template: id, fingerprint: now ? fingerprint : null, origin: now ? 'now' : 'backup', backup: now ? null : '20261129-120003', read: now ? D.ago(0) : D.ago(60 * 24 * 4), lines, copy: block(x.port, missing), reverse: block(x.port, [...missing].reverse().map((c) => remove[c])), cuts, waitS: cuts ? 300 : 120, neighbor: x.neighbor ? { type: 'cdp', name: x.neighbor.name } : null, notices: notices.map((a) => a[0]), texts: Object.fromEntries(notices.map((a, i) => [`notices.${i}`, { key: `port_plan.warning.${a[1]}`, data: a[2] }])) };
  };
  const offers = (y) => {
    const missing = y.lines.some((r) => r.doneBy === 'manual' && r.result !== 'outcome'), byOn = y.lines.some((r) => r.id === 'on' && r.result === 'pending'), running_ = y.phase === 'in_progress';
    const did = y.lines.some((r) => r.doneBy === 'tonatiuh' && r.when), bad = y.phase === 'failed' || y.phase === 'review';
    const not_ = (what) => y.closed ? ['Ya se dio por bueno', 'port_plan.reason.closed'] : what === 'revert' ? (bad ? null : ['No quedó nada por regresar', 'port_plan.reason.nothing_to_revert']) : what === 'acceptPlan' ? (bad || (y.phase === 'done' && did) ? null : ['No quedó nada por regresar', 'port_plan.reason.nothing_to_revert']) : bad ? ['Primero hay que regresarlo o darlo por bueno', 'port_plan.reason.unresolved'] : what === 'undo' && y.phase === 'done' && !did ? ['Tonatiuh no cambió nada que regresar', 'port_plan.reason.nothing_done'] : running_ ? ['El plan todavía corre', 'port_plan.reason.running'] : y.phase !== 'done' ? ['El puerto cambió después', 'port_plan.reason.change'] : what === 'check' ? (y.lines.some((r) => r.doneBy === 'manual') ? null : ['No hay nada que comprobar', 'port_plan.reason.nothing_applied']) : what === 'on' ? (!byOn ? ['El puerto ya está prendido', 'port_plan.reason.already_on'] : missing ? ['Falta comprobar lo que se pega, o prender de todos modos', 'error.plan.missing_check'] : null) : null;
    y.can = []; y.cannot = [];
    for (const what of ['check', 'on', 'undo', 'revert', 'acceptPlan']) { const m = not_(what); if (m) y.cannot.push({ what, reason: m[0], texts: { reason: { key: m[1], data: {} } } }); else y.can.push(what); }
  };
  const running = (y, steps, says, end = 'done') => {
    if (busy()) not(409, 'busy', 'Hay otra acción en curso');
    plans.set(y.id, y);
    delete y.texts; // a new detail: the old one's text key would say the old thing again
    Object.assign(y, { phase: 'in_progress', step: steps[0]?.[0] ?? 'applying', end: null, start: new Date().toISOString(), detail: '' }); offers(y); emit('plan', y);
    const archive = structuredClone(y), { start } = y, every = lasts / Math.max(1, steps.length);
    const gives = (i) => setTimeout(() => {
      if (y.phase !== 'in_progress' || y.start !== start) return; // it was cut halfway, and may already be running again
      const [step, line, f] = steps[i] ?? [];
      const badStreams = f?.() === 'badStreams';
      if (!badStreams && i + 1 < steps.length) { Object.assign(y, { step: steps[i + 1][0], line: steps[i + 1][1] }); emit('plan', y); return gives(i + 1); }
      void step; void line;
      if (badStreams) for (const r of y.lines) if (r.result === 'outcome' && r.doneBy === 'tonatiuh' && r.when) r.result = 'undone';
      Object.assign(y, { phase: badStreams ? 'undone' : end, step: null, line: null, end: new Date().toISOString(), detail: badStreams ? '«Descripción» no quedó: se regresó todo' : says() }); offers(y); emit('plan', y);
    }, every).unref();
    gives(0);
    return archive;
  };
  const busy = () => [...actions.values(), ...plans.values()].some((a) => a.phase === 'in_progress');
  // 1.20: the automatic group «Dispositivos comunes», like the core: below the others, with the personal devices that have no Node; not saved.
  const AUTO = '00000000-0000-4000-8000-00000000c0e5', PERSONAL = ['phone', 'tablet', 'computer', 'laptop'];
  const diag = () => {
    const gs = e.diagram.groups, withIt = new Set(e.diagram.nodes.map((n) => n.device));
    const devices = e.devices.filter((x) => x.stage !== 'retired' && !withIt.has(x.id) && PERSONAL.includes(x.type)).sort((a, b) => a.name.localeCompare(b.name)).map((x) => x.id);
    const x0 = gs.length ? Math.min(...gs.map((g) => g.x)) : 0, x1 = gs.length ? Math.max(...gs.map((g) => g.x + g.width)) : 400, y = Math.max(0, ...gs.map((g) => g.y + g.height), ...e.diagram.nodes.map((n) => n.y + 60)) + 60; // below everything, loose nodes included: otherwise they overlap
    return { ...e.diagram, links: e.links, groups: [...gs, { id: AUTO, title: 'Dispositivos comunes', color: '#918B7E', x: x0, y, width: Math.max(400, x1 - x0), height: 0, automatic: true, devices, texts: { title: { key: 'diagram.group.common', data: {} } } }] };
  };
  /** Like the core, devices only: matched by id; whatever the file lacks is retired. */
  const confirmWarning = (n) => ({ message: n === 1 ? '1 programada tiene aviso: entra desactivada y se confirma con PIN en Programadas' : `${n} programadas tienen aviso: entran desactivadas y se confirman con PIN en Programadas`, texts: { message: { key: 'import.warning.to_confirm', data: { n } } } });
  /** Like the core: new ones come in, changed ones are updated and removed ones are retired (with their history). */
  const apply = (a, s) => {
    const fresh = new Map(a.data.devices.map((x) => [x.id, x]));
    for (const x of s.adds.filter((c) => c.object === 'device')) e.devices.push(structuredClone(fresh.get(x.id)));
    for (const x of s.changes.filter((c) => c.object === 'device')) { const y = e.devices.find((z) => z.id === x.id); if (y) touch(y, Object.fromEntries(x.fields.map((k) => [k, structuredClone(fresh.get(x.id)[k])]))); }
    for (const x of s.removes.filter((c) => c.object === 'device')) { const y = e.devices.find((z) => z.id === x.id); if (y) touch(y, { stage: 'retired' }); }
  };
  const simulate = (a, withIt = false) => {
    if (a.format > 2) not(409, 'newer', `Es de Tonatiuh ${a.tonatiuh?.version ?? '?'} (formato ${a.format}), más nueva que esta (2026.12.02-abc1234def): pon esta al día antes de importarlo`);
    if (!Array.isArray(a.data?.devices) || !a.tonatiuh) not(400, 'format', 'No es un archivo exportado de Tonatiuh, o está dañado');
    const there = new Map(e.devices.map((x) => [x.id, x])), ids = new Set(a.data.devices.map((x) => x.id)), de = (x, fields = []) => ({ object: 'device', id: x.id, name: x.name, fields });
    const newOnes = a.data.devices.filter((x) => !there.has(x.id)), n = a.data.scheduledChanges?.length ?? 0;
    // 1.16: with the flag, each scheduled change that comes in or changes brings its detail; with a warning it comes in awaiting confirmation.
    const progs = !withIt ? [] : (a.data.scheduledChanges ?? []).flatMap((p) => {
      const y = scheduledChanges.find((z) => z.id === p.id), fields = y ? ['action', 'port', 'value', 'when'].filter((k) => JSON.stringify(p[k]) !== JSON.stringify(y[k])) : [];
      if (y && !fields.length) return [];
      const x = e.ports.find((z) => z.port === p.port), warning = x ? warningOf(x) : null;
      return [{ new: !y, c: { object: 'scheduledChange', id: p.id, name: `${p.action} en ${p.port}`, fields, scheduledChange: { switch: p.switch ?? 'switch', action: p.action, port: p.port, value: p.value ?? null, when: p.when, timezone: p.timezone ?? TIMEZONE, warning, enters: warning ? 'to_confirm' : 'active' } } }];
    }), toConfirm = progs.filter((x) => x.c.scheduledChange.enters === 'to_confirm').length;
    const conflicts = newOnes.flatMap((x) => x.interfaces.flatMap((i) => { const y = e.devices.find((z) => ids.has(z.id) && z.id !== x.id && z.interfaces.some((j) => j.mac === i.mac)); return y ? [{ ...de(x, ['interfaces.mac']), message: `La MAC ${i.mac} ya es de «${y.name}»`, texts: { message: { key: 'import.conflict.mac', data: { mac: i.mac, from: y.name } } } }] : []; }));
    return {
      fingerprint: createHash('sha256').update(JSON.stringify(a) + withIt + imported).digest('hex'), since: { format: a.format, version: a.tonatiuh.version, contract: a.tonatiuh.contract, exported: a.exported, who: a.who }, converted: false,
      adds: [...newOnes.map((x) => de(x)), ...progs.filter((x) => x.new).map((x) => x.c)],
      changes: a.data.devices.filter((x) => there.has(x.id)).map((x) => de(x, ['name', 'type', 'notes', 'labels', 'stage', 'location'].filter((k) => JSON.stringify(x[k]) !== JSON.stringify(there.get(x.id)[k])))).filter((x) => x.fields.length).concat(progs.filter((x) => !x.new).map((x) => x.c)),
      removes: e.devices.filter((x) => !ids.has(x.id) && x.stage !== 'retired').map((x) => de(x)),
      conflicts, withScheduledChanges: withIt, scheduledChanges: n,
      notices: [...(toConfirm ? [confirmWarning(toConfirm)] : []), ...newOnes.filter((x) => x.streams?.length).map((x) => ({ message: `«${x.name}» es nuevo y tiene video: falta su contraseña`, texts: { message: { key: 'import.warning.camera', data: { name: x.name } } } })), ...(n && !withIt ? [{ message: `Trae ${n} programadas: escriben en la red cuando les toque. Ni ellas ni las de aquí se tocan si no las pides`, texts: { message: { key: 'import.warning.scheduled_changes', data: { n } } } }] : [])],
    };
  };
  const eq = (id) => e.devices.find((x) => x.id === id) ?? not(404, 'not_found', 'Ese equipo no existe');
  const touch = (x, changes) => { Object.assign(x, changes, { revision: x.revision + 1 }); emit('inventory', { object: 'device', id: x.id, revision: x.revision }); return x; };
  const config = (id) => D.CONFIGS[id] ?? not(404, 'not_found', 'Ese respaldo no existe');
  const base = (c) => ({ stage: 'approved', vendor: '', model: '', owner: '', notes: '', state: 'unknown', stateSince: null, location: null, monitoring: null, networkRole: null, streams: [], replaces: null, revision: 1, icon: c.type, serial: '', softwareOs: '', softwareVersion: '', purchase: '', warranty: '', warrantyDays: null, labels: [], documents: [], softwareReading: null, ...c });

  // The reader gets neither the serial number nor the documents.
  const noDetail = (sess) => (x) => { if (sess?.role !== 'viewer') return x; const q = ({ serial: _s, documents: _d, ...r }) => ({ ...r, ...(r.softwareReading ? { softwareReading: { ...r.softwareReading, serial: null } } : {}) }); return x.data ? { ...x, data: x.data.map(q) } : q(x); };
  const warningOf = (x) => x.protected?.warning ?? (x.neighbor ? `Deja sin red a ${x.neighbor.name} y a sus clientes.` : null);
  const known = () => new Set([...e.devices.flatMap((x) => x.interfaces.map((i) => i.mac)), ...e.listPending.map((x) => x.mac), ...D.clients.map((x) => x.mac)]);

  const H = {
    homeSummary: summary, presence: () => D.presence,
    layout: () => home.layout,
    homeFloors: () => home.layout.floors.map(({ id, title }, i) => ({ id, title, heightCm: 260, widthCm: measures.get(id)?.[0] ?? null, depthCm: measures.get(id)?.[1] ?? null, ...(backgrounds.has(id) ? { background: backgrounds.get(id).meta } : {}), wallSegments: home.built.floors[i].wallSegments.map((m) => [...m.a, ...m.b]), rooms: home.built.floors[i].allRooms.map((c) => { const xs = c.polygon.map((v) => v[0]), ys = c.polygon.map((v) => v[1]), [x, y] = [Math.min(...xs), Math.min(...ys)]; return { name: c.name, x, y, width: Math.max(...xs) - x, depth: Math.max(...ys) - y, ...(c.polygon.length > 4 ? { points: c.polygon } : {}) }; }) })),
    presenceTimeline: () => { const already = (m) => new Date(Date.now() - m * 6e4).toISOString(); /* with the current time: otherwise after a few minutes another gap shows at the end */ return [{ since: already(1440), until: already(800), atHome: true, floor: 'p1' }, { since: already(800), until: already(600), atHome: false, floor: null } /* 1.16: no reading from 600 to 330 min: a gap */, { since: already(330), until: already(0), atHome: true, floor: 'pb' }]; },
    diagram: diag,
    saveDiagram: ({ b }) => { const here = b.nodes.filter((n) => n.group === AUTO).map((n) => e.devices.find((x) => x.id === n.device)); if (here.some((x) => x && !PERSONAL.includes(x.type) && x.type !== 'other')) not(400, 'common_only', 'Ese grupo se llena solo con equipos personales (y los sin clasificar que se ven por Wi-Fi)'); /* 1.21: the code the Architect decided on; no texts, to prove the code is enough */ if (b.revision !== e.diagram.revision) not(409, 'conflict', 'Alguien guardó antes', { current: diag() }); Object.assign(e.diagram, { nodes: b.nodes.filter((n) => n.group !== AUTO), groups: b.groups.filter((g) => !g.automatic && g.id !== AUTO), revision: e.diagram.revision + 1 }); emit('inventory', { object: 'diagram', id: 'main', revision: e.diagram.revision }); return diag(); },
    createLink: ({ b }) => { const x = { id: randomUUID(), ...b, origin: 'manual', mbps: null }; e.links.push(x); return x; },
    editLink: ({ b, p }) => Object.assign(e.links.find((x) => x.id === p.link) ?? not(404, 'not_found', 'No existe'), b),
    deleteLink: ({ p }) => { e.links = e.links.filter((x) => x.id !== p.link); },
    wifiClients: ({ q, sess }) => noWallIp([...(ewcNoData ? (tplinkSim ? [] : not(503, 'no_data', 'El controlador Wi-Fi todavía no ha dado datos')) : D.clients), ...(tplinkSim ? TPLINK.map(fromTplink) : [])].filter((c) => !q.get('ap') || c.ap === q.get('ap')), sess),
    wifiClientDetail: ({ p, q, sess }) => detail(decodeURIComponent(p.mac), Number(q.get('hours') ?? 24), sess?.role === 'wall'), aps: () => D.apList, neighbors: () => D.neighbors, distanceMap: () => D.map, unidentified: ({ sess }) => noWallIp(D.clients.filter((c) => !c.device), sess),
    switch: () => ({ ...D.sw(), ports: e.ports, ...(e.ports === basement ? { name: 'sotano-sw', model: 'GS308T', description: 'Smart Managed Pro Switch', unknowns: ['poe', 'lldp'] } : {}) }), // an snmp switch says what it is
    agent: ({ p }) => agents.get(p.device) ?? not(404, 'none', 'Este equipo no tiene agente'),
    createAgent: ({ p }) => { if (agents.has(p.device)) not(409, 'already', 'Este equipo ya tiene agente: rota su contraseña o revócalo'); const u = userOf(p.device), a = { user: u, topic: topicOf(u), created: new Date().toISOString(), rotated: null, last: null, dropped: 0, broker: 'pending' }; agents.set(p.device, a); return withKey(a); },
    rotateAgent: ({ p }) => { const a = agents.get(p.device) ?? not(404, 'none', 'Este equipo no tiene agente'); a.rotated = new Date().toISOString(); a.broker = 'pending'; return withKey(a); },
    revokeAgent: ({ p }) => { const a = agents.get(p.device); if (!a || a.revoked) not(404, 'none', 'Este equipo no tiene agente'); Object.assign(a, { revoked: new Date().toISOString(), broker: 'pending' }); return { broker: a.broker }; },
    discoveredCameras: () => discovered,
    discoverCameras: () => { if (Date.now() - lastSearch < 60_000) not(429, 'limit', 'Ya se preguntó hace menos de un minuto: espera un poco'); lastSearch = Date.now(); return (discovered = { ...viewsCameras(), when: new Date().toISOString() }); },
    testCamera: ({ b }) => { // like the core: house IPs only; the password is neither stored nor returned
      if (!/^(192\.0\.2\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(b.ip)) not(400, 'outside_ip', `${b.ip} no es una dirección de la casa`);
      if (b.password === 'bad') return { ok: false, reason: 'La cámara no aceptó el usuario o la contraseña', ...NO_TEST, codec: null, basic: false, texts: { reason: { key: 'camera.test.credential', data: {} } } };
      if (b.password === 'basic-only') return { ok: false, reason: 'La cámara solo acepta la contraseña sin cifrar (Basic por http): no se le mandó', ...NO_TEST, codec: null, basic: false, texts: { reason: { key: 'camera.test.basic_unencrypted', data: {} } } }; // 1.16: not attempted
      if (b.type === 'rtsp') return { ok: true, reason: null, ...NO_TEST, codec: 'H264', basic: true }; // the example one asks for Basic
      if (b.type === 'tapo' || b.type === 'dahua') return { ok: true, reason: null, ...NO_TEST, codec: 'H264', basic: false }; // the stream it will get: no ONVIF profiles
      return { ...example('testCamera'), chosen: b.profile ?? 'perfil_2' };
    },
    switches: () => [{ key: 'switch', main: true, device: e.devices.find((x) => x.type === 'switch')?.id ?? null, name: 'Switch', source: 'switch', writes: true, ports: e.ports.length, read: D.ago(0) }, ...(switches ? [{ key: 'sotano', main: false, device: null, name: 'sotano', source: 'sw-basement', writes: !readsBasement, ports: basement.length, read: D.ago(0) }] : [])],
    port: ({ p }) => { const x = e.ports.find((y) => y.port === decodeURIComponent(p.port)) ?? not(404, 'not_found', 'Ese puerto no existe'); return { port: x, series: [D.series(`sw.${x.port}.in`, 'bit/s', 24, x.inBps / 2, x.inBps / 4), D.series(`sw.${x.port}.out`, 'bit/s', 24, x.outBps / 2, x.outBps / 4)] }; },
    networkEvents: ({ q }) => { const or = q.get('object'), macs = or ? [or, ...(e.devices.find((x) => x.id === or)?.interfaces.map((i) => i.mac) ?? [])] : null, l = D.networkEvents.filter((x) => !macs || macs.includes(x.object)), d = Number(q.get('cursor') ?? 0), n = Number(q.get('limit') ?? 100); return { data: l.slice(d, d + n), next: d + n < l.length ? String(d + n) : null }; },
    macRecord: ({ p: { mac } }) => { const p = { mac: decodeURIComponent(mac) }; const t = tplinkSim && TPLINK.find((y) => y.mac === p.mac); if (t) { const { device: _e, ...x } = H.record({ p: { device: D.uid(16) }, q: new URLSearchParams() }); return { ...x, mac: p.mac, byAp: { 'TP-Link': x.minutes }, byBand: t.band ? { [t.band]: x.minutes } : {}, signal: null }; } /* 1.19: its history is already in the series */ if (!known().has(p.mac)) not(404, 'not_found', 'Eso nunca se ha visto en la red'); const { device: _e, ...x } = H.record({ p: { device: D.uid(16) }, q: new URLSearchParams() }); return { ...x, mac: p.mac }; },
    addresses: () => ({ network: '192.0.2.0/24', dhcpStart: '192.0.2.101', addresses: D.addresses }),
    search: ({ q }) => { const t = (q.get('q') ?? '').toLowerCase(); return e.devices.filter((x) => `${x.name} ${x.interfaces.map((i) => `${i.ip} ${i.mac}`).join(' ')}`.toLowerCase().includes(t)).slice(0, 8).map((x) => ({ type: x.interfaces[0]?.where?.startsWith('AP') ? 'wifi' : 'cable', device: x.id, name: x.name, mac: x.interfaces[0]?.mac ?? '', ip: x.interfaces[0]?.ip ?? null, where: x.interfaces[0]?.where ?? '', view: x.interfaces[0]?.view ?? null })); },
    listDevices: ({ q, sess }) => noDetail(sess)( ({ data: e.devices.filter((x) => (q.get('stage') ? x.stage === q.get('stage') : x.stage !== 'retired') && (!q.get('type') || x.type === q.get('type'))), next: null })),
    createDevice: ({ b }) => { review(b); const { macs = [], ...r } = b; const x = { ...base(r), id: randomUUID(), interfaces: macs.map((m) => { const a = e.listPending.find((y) => y.mac === m); return { id: randomUUID(), mac: m, privateMac: a?.privateMac ?? false, vendor: a?.vendor ?? '', ip: a?.ip ?? null, ipMode: 'dhcp', expectedIp: null, view: a?.last ?? null, where: a?.where ?? null }; }) }; e.devices.push(x); e.listPending = e.listPending.filter((y) => !macs.includes(y.mac)); emit('inventory', { object: 'device', id: x.id, revision: 1 }); return x; },
    listPending: () => e.listPending, approve: ({ b }) => { e.listPending = e.listPending.filter((x) => !b.macs.includes(x.mac)); },
    replacementPlan: ({ q }) => ({ name: eq(q.get('old')).name, inherits: ['name', 'location', 'monitoring', 'enlaces del diagrama', 'notes'], steps: [`Reserva la IP para ${q.get('mac')} en el módem`, 'Si es cámara, escribe su contraseña una vez', 'Desconecta el equipo viejo'] }),
    replace: ({ b }) => { const v = eq(b.old); v.stage = 'retired'; const x = { ...structuredClone(v), id: randomUUID(), stage: 'in_use', replaces: v.id, revision: 1 }; x.interfaces = [{ ...x.interfaces[0], id: randomUUID(), mac: b.mac }]; e.devices.push(x); return x; },
    catalogs: () => ({ types: TYPES, icons: TYPES }),
    guides: () => [{ device: 'AP', steps: ['Revisa que el puerto entregue PoE', 'Reinicia el PoE desde su puerto', 'Si no vuelve en 5 minutos, cambia el cable'] }, { device: 'Cámara', steps: ['Mira si contesta el ping', 'Revisa su corriente', 'Quita y pon su flujo en Cámaras'] }, { device: 'Módem', steps: ['Espera 3 minutos', 'Apágalo 30 segundos', 'Llama al proveedor con el reporte de Proveedor'] }],
    bambu: () => ({ device: D.uid(11), online: true, state: 'printing', progress: 64, layer: 188, layers: 294, remainingS: 4980, ends: D.ago(-83), task: 'Soporte de pared', cover: null, camera: null, nozzle: { current: 219, target: 220 }, bed: { current: 60, target: 60 }, light: true, ams: [{ tray: 1, material: 'PLA', color: '#E8E2D4', active: true }, { tray: 2, material: 'PLA', color: '#1B1B1E', active: false }, { tray: 3, material: 'PETG', color: '#B88A2B', active: false }, { tray: 4, material: 'TPU', color: '#6E6A62', active: false }], amsHumidity: 3, errors: [], read: D.ago(0) }),
    printer: () => ({ device: D.uid(10), state: 'ready', online: true, inks: [{ color: 'black', percentage: 72 }, { color: 'cyan', percentage: 54 }, { color: 'magenta', percentage: 61 }, { color: 'yellow', percentage: 23 }] }),
    computers: () => [{ device: D.uid(8), cpu: 18, ram: 46, disk: 61, disks: [{ name: 'C:', pct: 61 }, { name: 'E:', pct: null }], uptimeH: 31.5, ssh: true, read: new Date(Date.now() - 6e4).toISOString() }], // with the current time: D.ago counts from process start and goes stale in a long run
    routerTplink: () => ({ device: D.uid(21), clients: 3, online: true }),
    device: ({ p, sess }) => noDetail(sess)(eq(p.device)),
    editDevice: ({ p, b, pin }) => { const x = eq(p.device);
      if (pin === '8888') not(423, 'blocked', 'PIN bloqueado 15 minutos'); if (pin === '9999') not(403, 'pin', 'Ese PIN no es');
      // 1.16: changing the IP, MAC or stream without a PIN leaves the video password as missing
      const touches = (b.changes?.streams || (b.changes?.interfaces && JSON.stringify(b.changes.interfaces.map((i) => [i.mac, i.expectedIp])) !== JSON.stringify(x.interfaces.map((i) => [i.mac, i.expectedIp])))) && !pin;
      if (touches && b.revision === x.revision) for (const f of [...(b.changes.streams ?? []), ...(x.streams ?? [])]) f.secret = 'missing'; if (b.revision !== x.revision) not(409, 'conflict', 'Alguien lo cambió antes', { current: x }); review(b.changes ?? {}); const { macs: _m, interfaces, ...c } = b.changes ?? {}; if (interfaces) c.interfaces = interfaces.map((n) => { const v = x.interfaces.find((y) => y.mac === n.mac); return v ? { ...v, ...n } : { id: randomUUID(), privateMac: false, vendor: '', ip: null, ipMode: 'dhcp', expectedIp: null, view: null, where: null, ...n }; }); e.revisions.unshift({ id: randomUUID(), when: new Date().toISOString(), who: 'admin', object: 'device', objectId: x.id, summary: 'Editó el equipo', before: { name: x.name }, after: { name: c.name ?? x.name }, undone: false }); if ('warranty' in c) c.warrantyDays = c.warranty ? Math.round((Date.parse(c.warranty) - Date.parse(new Date().toISOString().slice(0, 10))) / 864e5) : null; return touch(x, c); },
    deleteDevice: ({ p, q }) => { if (q.get('confirm') !== eq(p.device).name) not(409, 'confirm', 'El nombre no coincide'); e.devices = e.devices.filter((x) => x.id !== p.device); },
    retireDevice: ({ p }) => touch(eq(p.device), { stage: 'retired' }), reactivateDevice: ({ p }) => touch(eq(p.device), { stage: 'in_use' }), moveDevice: ({ p, b }) => touch(eq(p.device), { location: b }), removeLocation: ({ p }) => touch(eq(p.device), { location: null }), setSecret: () => undefined,
    record: ({ p, q }) => eq(p.device).name === 'Cámara anterior' ? { device: p.device, days: Number(q.get('days') ?? 7), first: null, last: null, minutes: 0, byAp: {}, byBand: {}, ssids: [], signal: null, perHour: Array(24).fill(0), hops: 0, exits: 0, ips: [], ports: [] } : ({ device: eq(p.device).id, days: Number(q.get('days') ?? 7), first: D.ago(60 * 24 * 60), last: D.ago(1), minutes: 8120, byAp: { 'AP Norte': 5200, 'AP Centro': 2400, 'AP Sur': 520 }, byBand: { '5 GHz': 7100, '2.4 GHz': 1020 }, ssids: ['RedEjemplo'], signal: { min: -78, avg: -57, max: -42 }, perHour: Array.from({ length: 24 }, (_, i) => Math.round(30 + 28 * Math.sin((i - 7) / 3.8))), hops: 31, exits: 9, ips: [eq(p.device).interfaces[0]?.ip ?? '192.0.2.99'], ports: [] }),
    revisions: ({ p }) => ({ data: e.revisions.filter((r) => r.objectId === p.device), next: null }),
    undo: ({ p }) => Object.assign(e.revisions.find((r) => r.id === p.revision) ?? not(404, 'not_found', 'No existe'), { undone: true }),
    listCameras: () => D.cameras, cameraStream: ({ p }) => (D.cameras.some((c) => c.id === decodeURIComponent(p.camera)) || not(404, 'not_found', 'Esa cámara no existe')) && ({ webrtc: '/video/ws?src=ex&key=k1', mse: '/video/mse?src=ex&key=k1', key: 'k1', expires: new Date(Date.now() + 60000).toISOString() }),
    health: () => [...D.health, ...(nearConnector ? [{ level: 'review', rule: 'limit_near_connector', object: 'tplink', device: null, what: 'La entrega más grande de «tplink» fue de 700 KB: más de la mitad de su tope (1024 KB)', review: 'Subir su lecturaKb en conectores.yaml antes de que se descarte una lectura', texts: { what: { key: 'finding.connector_near_limit.what', data: { connector: 'tplink', kb: 700, limit: 1024 } }, review: { key: 'finding.connector_near_limit.review', data: {} } } }] : []), ...(tplinkSource === 'rejection' ? [{ level: 'problem', rule: 'tplink_rejection', object: 'TP-Link', device: null, what: 'El TP-Link rechazó la entrada (la contraseña o el protocolo)', review: 'TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; si están bien, el aparato pide otro protocolo y hay que reportarlo. Tonatiuh no vuelve a intentar hasta que cambien los secretos', texts: { what: { key: 'finding.tplink_rejection.what', data: {} }, review: { key: 'finding.tplink_rejection.review', data: {} } } }] : [])], incidents: () => D.incidents,
    snapshot: ({ q, sess }) => { const t = new Date(q.get('when')).getTime(), k = Math.abs(Math.round((D.NOW - t) / 6e5)); return { when: new Date(t).toISOString(), wifiSince: new Date(t - 20000).toISOString(), clients: noWallIp(D.clients.filter((_, i) => (i * 7 + k) % 5 !== 0).map((c, i) => ({ ...c, rssi: c.rssi === null ? null : c.rssi - ((i + k) % 6) })), sess), ports: e.ports.map((x, i) => ({ port: x.port, description: x.description, state: (i + k) % 13 === 6 ? 'down' : x.state, mbps: x.mbps, inBps: Math.round((x.inBps ?? 0) * (0.3 + ((k + i) % 7) / 6)), outBps: Math.round((x.outBps ?? 0) * (0.3 + ((k + i) % 5) / 5)) })), rings: D.rings }; },
    statistics: ({ q }) => Array.from({ length: Number(q.get('days') ?? 14) }, (_, i) => ({ date: new Date(D.NOW - i * 864e5).toISOString().slice(0, 10), maxClients: 14 + (i * 5) % 7, peakHour: `${19 + (i % 4)}:10`, new: i % 4 ? 0 : 1, hops: 40 + (i * 11) % 30, portOutages: i % 5 ? 0 : 2, topPorts: [{ port: 'Gi0/1', bytes: 41e9 + i * 1e9 }, { port: 'Gi0/6', bytes: 18e9 }, { port: 'Gi0/10', bytes: 11e9 }], presenceMinutes: { 'Teléfono A': 900 - i * 13, 'Teléfono B': 640 + i * 9 } })),
    metricKeys: () => ['net.latency', 'net.download', 'sw.temperature', 'sw.cpu', ...D.apList.flatMap((a) => [`ap.${a.name}.clients`, `ap.${a.name}.2.4.channel_utilization`, `ap.${a.name}.5.channel_utilization`]), ...D.ports.map((p) => `sw.${p.port}.discards`), ...D.clients.map((c) => `wifi.${c.mac}.rssi`), 'host.temperature', 'host.undervoltage', `pc.${D.uid(8)}.cpu`, `pc.${D.uid(8)}.ram`],
    metric: ({ p, q }) => { const k = decodeURIComponent(p.key), signal = /^wifi\.(.+)\.rssi$/.exec(k)?.[1]; if (signal && !D.clients.some((c) => c.mac === signal && c.rssi !== null)) return { key: k, unit: 'dBm', perHour: Number(q.get('hours') ?? 24) > 24, points: [] }; const [u, b, a] = { 'net.latency': ['ms', 13, 3], 'net.download': ['Mb/s', 90, 8], 'sw.temperature': ['°C', 48, 2], 'sw.cpu': ['%', 12, 5], 'host.temperature': ['°C', 55, 4], [`pc.${D.uid(8)}.cpu`]: ['%', 24, 14], [`pc.${D.uid(8)}.ram`]: ['%', 46, 7] }[k] ?? (/^ap\..*clients$/.test(k) ? ['clients', 5, 2] : /channel_utilization$/.test(k) ? ['%', 30, 12] : /discards$/.test(k) ? ['packets/h', 40, 30] : /^wifi\..*rssi$/.test(k) ? ['dBm', -58, 8] : /undervoltage$/.test(k) ? ['0/1', 0, 0] : not(404, 'not_found', 'Esa métrica no existe')); return D.series(k, u, Number(q.get('hours') ?? 24), b, a, k === 'net.latency' ? 6 : 0); },
    internet: () => D.internet, provider: () => ({ name: 'Internet de Ejemplo', days: D.days, months: D.months }),
    firstRun: () => ({ pending: firstRun.pending, caFingerprint: example('firstRun').caFingerprint }),
    claimFirstRun: ({ b }) => {
      if (!firstRun.pending) not(404, 'done', 'El primer arranque ya se hizo', undefined, { message: { key: 'error.first_run.done', data: {} } });
      if (firstRun.faults >= 5) not(429, 'limit', 'Demasiados intentos: espera 900 s', undefined, { message: { key: 'error.first_run.limit', data: { seconds: 900 } } });
      if (b.code.toUpperCase() !== 'ABCD2345') { firstRun.faults++; not(401, 'code', 'Ese código no es', undefined, { message: { key: 'error.first_run.code', data: {} } }); }
      firstRun.token = randomBytes(24).toString('hex'); return { token: firstRun.token, expires: new Date(Date.now() + 18e5).toISOString() };
    },
    finishFirstRun: ({ b }) => { if (!firstRun.pending || b.token !== firstRun.token) not(401, 'token', 'La ficha no vale o venció: vuelve a escribir el código', undefined, { message: { key: 'error.first_run.token', data: {} } }); firstRun.pending = false; },
    observed: () => [...e.devices.filter((x) => x.stage === 'in_use').flatMap((x) => x.interfaces.map((i) => ({ ip: i.ip, mac: i.mac, vendor: i.vendor || null, suggestedName: x.name, lastSeen: i.view ?? D.ago(0), connected: x.state !== 'down', inInventory: true }))), ...e.listPending.map((x) => ({ ip: x.ip, mac: x.mac, vendor: x.vendor || null, suggestedName: x.vendor ? `Equipo de ${x.vendor}` : null, lastSeen: x.last, connected: true, inInventory: false }))],
    approveAll: () => { const l = e.listPending; for (const x of l) H.createDevice({ b: { name: x.vendor ? `Equipo de ${x.vendor}` : x.mac, type: 'other', macs: [x.mac] } }); return { approved: l.length }; },
    power: () => ({ watts: 38.6, kwhPerMonth: 27.8, hours: 215, gaps: [{ since: D.ago(60 * 24 * 9), until: D.ago(60 * 24 * 8.5) }], ports: e.ports.filter((x) => x.poe?.watts).map((x) => ({ port: x.port, description: x.description, watts: x.poe.watts, kwhPerMonth: Math.round(x.poe.watts * 7.2) / 10 })) }),
    importFloors: ({ b }) => {
      const ext = b.flatMap((p) => p.rooms.flatMap((c) => c.points ?? [[c.x + c.width, c.y + c.depth]])), lot = [Math.max(100, ...ext.map((q) => q[0])), Math.max(100, ...ext.map((q) => q[1]))];
      setLayout({ lot, floors: b.map((p) => ({ id: p.id, title: p.title, rooms: p.rooms.map((c) => ({ name: c.name, type: 'room', open: false, polygon: c.points ?? [[c.x, c.y], [c.x + c.width, c.y], [c.x + c.width, c.y + c.depth], [c.x, c.y + c.depth]], style: null, note: null, label: null, lying: null })), stairs: null, entrance: null })) });
      return H.homeFloors();
    },
    createFloor: ({ b }) => {
      const l = home.layout.floors;
      if (l.length >= 8) not(409, 'limit_floors', 'Hasta 8 pisos');
      let n = l.length; while (l.some((x) => x.id === `p${n}`)) n++;
      const id = `p${n}`, fresh = { id, title: b.title, rooms: [], stairs: null, entrance: null };
      measures.set(id, [b.widthCm, b.depthCm]);
      setLayout(withLot([...l.slice(0, b.order ?? l.length), fresh, ...l.slice(b.order ?? l.length)]));
      return H.homeFloors().find((x) => x.id === id);
    },
    editFloor: ({ p, b }) => {
      const l = home.layout.floors.filter((x) => x.id !== p.floor), east = home.layout.floors.find((x) => x.id === p.floor) ?? not(404, 'not_found', 'Ese piso no existe', undefined, { message: { key: 'error.floor_plan.floor', data: {} } });
      measures.set(p.floor, [b.widthCm, b.depthCm]);
      const i = b.order ?? home.layout.floors.indexOf(east);
      setLayout(withLot([...l.slice(0, i), { ...east, title: b.title }, ...l.slice(i)]));
      return H.homeFloors().find((x) => x.id === p.floor);
    },
    removeFloor: ({ p }) => {
      if (!home.layout.floors.some((x) => x.id === p.floor)) not(404, 'not_found', 'Ese piso no existe', undefined, { message: { key: 'error.floor_plan.floor', data: {} } });
      measures.delete(p.floor);
      setLayout(withLot(home.layout.floors.filter((x) => x.id !== p.floor)));
      for (const x of e.devices) if (x.location?.floor === p.floor) x.location = null;
    },
    removeFloorBackground: ({ p }) => { if (!backgrounds.delete(p.floor)) not(404, 'not_found', 'Ese piso no tiene fondo'); },
    connectorTypes: () => WITH_TYPES, supportedDevices: () => DEVICES, networkControllers: ({ sess }) => (noControllers ? [] : D.controllers().map((x) => (x.error && sess.role !== 'admin' ? { ...x, error: 'The device is not responding', texts: { error: { key: 'error.device.not_answering', data: {} } } } : x))), // like the core: outside the admin, a source's public error
    connectorBlocks: () => [...blocks.values()],
    setConnectorBlock: ({ p, b, sess }) => {
      const t = blockChecks(p.connector, b), before = blocks.get(t.id), now = new Date().toISOString();
      const perItem = Object.keys(b.secrets ?? {}).filter((n) => /^(SNMP|SW)_[A-Z0-9_]{1,24}_(USER|AUTH|PRIV|COMMUNITY)$/.test(n) && !t.secrets.some((x) => x.name === n)); // like SecretHas: each element's
      // Like the core (verification 0.4 VK3): a row that is gone takes its secrets with it.
      const rowKeys = new Set(t.fields.filter((c) => c.items).flatMap((c) => (Array.isArray(b.fields[c.name]) ? b.fields[c.name] : []).map((r) => String(r.key).toUpperCase().replaceAll('-', '_'))));
      const live = (n) => !/^(SNMP|SW)_[A-Z0-9_]{1,24}_(USER|AUTH|PRIV|COMMUNITY)$/.test(n) || t.secrets.some((x) => x.name === n) || [...rowKeys].some((k) => new RegExp(`^(SNMP|SW)_${k}_(USER|AUTH|PRIV|COMMUNITY)$`).test(n));
      const secrets = Object.fromEntries([...t.secrets.map((x) => x.name), ...perItem, ...Object.keys(before?.secrets ?? {})].filter(live).map((n) => [n, b.secrets && n in b.secrets ? b.secrets[n] !== null : !!before?.secrets[n]]));
      const x = { id: t.id, fields: b.fields, secrets, changed: now, who: sess.user ?? 'admin', reload: { state: 'pending', changed: now, armed: before?.reload.armed ?? null, error: null } };
      blocks.set(t.id, x);
      setTimeout(() => { if (blocks.get(t.id) === x) x.reload = { ...x.reload, state: 'up_to_date', armed: new Date().toISOString() }; }, 300).unref();
      return x;
    },
    removeConnectorBlock: ({ p }) => { if (!blocks.delete(p.connector)) not(404, 'not_found', 'Ese conector no tiene bloque'); },
    testConnector: async ({ p, b }) => {
      const t = blockChecks(p.connector, b), before = blocks.get(t.id);
      // Like the core (audit 0.2): with another target, the saved secrets are not used.
      const destination = (c) => JSON.stringify(t.fields.filter((x) => ['ip', 'url', 'address', 'list'].includes(x.type)).map((x) => c?.[x.name] ?? null));
      if (before && t.secrets.length && destination(before.fields) !== destination(b.fields) && !Object.keys(b.secrets ?? {}).length) { const l = t.secrets.map((x) => x.name).join(', '); not(400, 'other_destination', `Con otro destino, escribe sus secretos para probar (${l}): los guardados solo van adonde ya iban`, { secrets: l }, { message: { key: 'error.connector.other_destination', data: { secrets: l } } }); }
      if (testing) not(429, 'test_busy', 'Ya hay una prueba en curso: espera a que termine', undefined, { message: { key: 'error.connector.test_busy', data: {} } });
      testing = true;
      try { await new Promise((ok) => setTimeout(ok, testLasts).unref()); } finally { testing = false; }
      const badStreams = badTest ?? (JSON.stringify(b.fields).includes('192.0.2.250') ? 'No contestó en 5 s' : null);
      const unknowns = /^http:/i.test(String(b.fields[`${t.id}.url`] ?? '')) ? { unknowns: ['http_clear_text'] } : {}; // like the core (VC4): said whether it worked or not
      return badStreams ? { ok: false, durationMs: testLasts, read: [], error: badStreams, ...unknowns } : { ok: true, durationMs: testLasts, read: t.sources.map((f, i) => ({ source: f, count: [16, 4, 12][i % 3], version: i ? null : 'EJ 1.2' })), error: null, ...unknowns };
    },
    hostHealth: () => (host.isRaspberryPi ? { isRaspberryPi: true, temperature: 54.2, undervoltageNow: false, undervoltageSinceBoot: false, throttledNow: false, throttledSinceBoot: false, diskPct: 38, diskFreeGb: 17.4, ramPct: 41, load: 0.62, uptimeH: 612, ...host } : { isRaspberryPi: false, temperature: null, diskPct: 38, diskFreeGb: 17.4, ramPct: 41, load: 0.62, uptimeH: 612, ...host }),
    syslog: ({ q }) => ({ data: [['switch', 5, '%LINK-3-UPDOWN', 'Interface GigabitEthernet0/7, changed state to up', 92], ['switch', 3, '%LINK-3-UPDOWN', 'Interface GigabitEthernet0/7, changed state to down', 94], ['wifi', 6, '%CLIENT-6-JOIN', 'Cliente 00:00:5e:00:53:16 entró en AP Sur', 3], ['wifi', 4, '%RADIO-4-POWER', 'AP Azotea bajó potencia en 5 GHz', 220], ['switch', 6, '%SYS-6-CONFIG_I', 'Configured from console by admin on vty0', 1400]].map(([sender, severity, code, text, m]) => ({ when: D.ago(m), sender, severity, code, text })).filter((x) => (!q.get('sender') || x.sender === q.get('sender')) && (!q.get('severity') || x.severity <= Number(q.get('severity')))), next: null }),
    configChanges: () => [{ when: D.ago(1400), sender: 'switch', who: 'admin', since: '192.0.2.60', text: 'Configuró desde vty0' }, { when: D.ago(9000), sender: 'wifi', who: 'admin', since: '192.0.2.60', text: 'Cambió el canal de AP Norte' }],
    auditLog: () => ({ data: D.auditLog, next: null }), verifyAuditLog: () => ({ intact: true, lines: 412, firstFailure: null, verified: D.ago(600) }),
    listBackups: () => [...e.backups, ...(switches ? [{ device: 'sotano', name: 'Switch sotano', automatic: true, start: true, backups: [{ id: '20261129-120500', type: 'text', bytes: 2210, taken: D.ago(9), origin: 'weekly' }], texts: { name: { key: 'backup.device.other_switch', data: { name: 'sotano' } } } }] : [])],
    // Templates: like templates.yaml and the core's plan, with synthetic data.
    portTemplates: ({ p }) => { const x = portOf(p.port), not = forbidden(x); return { templates: ['ap', 'pc'].map((id) => ({ id, name: id === 'ap' ? 'Para AP' : 'Para PC', fields: [{ id: 'description', type: 'string', today: x.description || null, max: 64, pattern: '^[!-~]([ -~]*[!-~])?$' }, ...(id === 'pc' ? [{ id: 'vlan', type: 'vlan', today: x.vlan === null ? null : String(x.vlan), options: D.sw().vlans }] : [])], whyNot: not, texts: { name: { key: `template.${id}.name`, data: {} }, ...(not ? { whyNot: { key: 'port_plan.reason.forbidden', data: {} } } : {}) } })), last: [...plans.values()].filter((y) => y.port === x.port).at(-1) ?? null }; },
    dryRun: async ({ p, q, sess }) => {
      const x = portOf(p.port), id = q.get('template');
      if (forbidden(x)) not(403, 'plan', `En ${x.port} no se aplican plantillas`);
      if (x.odd) not(403, 'not_recognized', `Puerto con configuración que no reconozco: ${x.odd}`);
      if (q.get('read') === 'true') { if (sess?.role !== 'admin') not(403, 'no_permission', 'Leer el equipo es solo de quien administra'); await task('read_config', 'switch', 'Switch 3560-CX', sess.user, () => ({}), () => ({ text: 'configuración leída', key: 'task.read' })); }
      return simulates(x, id, q.get('description') ?? x.description, Number(q.get('vlan') ?? x.vlan ?? 1), q.get('read') === 'true');
    },
    applyPlan: ({ p, q, b, sess }) => {
      const x = portOf(p.port), s = simulates(x, b.template, b.description ?? x.description, b.vlan ?? x.vlan ?? 1, true);
      if (forbidden(x)) not(403, 'plan', `En ${x.port} no se aplican plantillas`);
      if ([...plans.values()].some((z) => z.port === x.port && !z.closed && z.can.some((k) => k === 'undo' || k === 'revert'))) not(409, 'not_closed', `${x.port} tiene un plan sin cerrar: deshazlo, regrésalo o dalo por bueno`);
      if (noLive) not(409, 'no_config', 'Para aplicar hace falta el simulacro con la configuración leída ahora');
      if (b.fingerprint !== s.fingerprint) not(409, 'change', 'El puerto ya no está como en el simulacro: vuelve a hacerlo');
      if (s.cuts && !b.confirmed) not(428, 'confirm_missing', 'Puede cortarle la energía a lo que está conectado');
      const y = { id: randomUUID(), ...(q.get('switch') ? { switch: q.get('switch') } : {}), port: x.port, template: b.template, phase: 'in_progress', step: 'applying', line: null, lines: s.lines.map(({ state, reason: _m, ...r }) => ({ ...r, result: state === 'already_set' ? 'outcome' : 'pending', read: null, when: null })), copy: s.copy, reverse: s.reverse, neighbor: s.neighbor, detail: '', start: new Date().toISOString(), end: null, durationS: 120, who: sess.user, can: [], cannot: [] };
      const ago = y.lines.filter((r) => r.doneBy === 'tonatiuh' && r.id !== 'on' && r.result === 'pending');
      if (s.lines.every((r) => r.state === 'already_set')) not(409, 'nothing', 'No hay nada que aplicar: ya está todo');
      return running(y, [...ago.map((r) => ['applying', r.id, () => { if (badPlan) { r.result = 'not_applied'; r.read = r.before; return 'badStreams'; } r.result = 'outcome'; r.when = new Date().toISOString(); if (r.id === 'description') x.description = b.description; if (r.id === 'vlan') x.vlan = b.vlan; if (r.id === 'poe') x.poe = { ...x.poe, state: 'off', watts: 0 }; }]), ['waiting_for_neighbor', null, () => {}]], () => y.lines.some((r) => r.result === 'pending') ? 'listo; falta comprobar lo pegado y prender' : 'quedó como el simulacro');
    },
    planState: ({ p }) => plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe'),
    checkPlan: async ({ p, sess }) => {
      const y = plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe');
      await task('read_config', 'switch', 'Switch 3560-CX', sess.user, () => ({}), () => ({ text: 'configuración leída', key: 'task.read' }));
      for (const r of y.lines) if (r.doneBy === 'manual' && r.result !== 'outcome') Object.assign(r, { result: pasted.has(r.id) ? 'outcome' : r.id === 'storm' ? 'different' : r.id === 'mode' ? 'unknown' : 'missing', read: r.id === 'storm' && !pasted.has(r.id) ? 'storm-control broadcast level 20.00' : null, when: new Date().toISOString() });
      y.copy = block(y.port, y.lines.filter((r) => r.doneBy === 'manual' && r.result !== 'outcome').map((r) => r.command));
      offers(y); emit('plan', y); return y;
    },
    enablePlanPort: ({ p, b }) => {
      const y = plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe'), r = y.lines.find((z) => z.id === 'on');
      if (!y.can.includes('on') && !b.anyway) not(409, 'check_missing', 'Falta comprobar lo que se pega, o prender de todos modos');
      return running(y, [['turningOn', 'on', () => { r.result = 'outcome'; r.when = new Date().toISOString(); portOf(y.port).state = 'up'; }], ['waiting_for_link', null, () => {}]], () => 'quedó como el simulacro');
    },
    undoPlan: ({ p }) => { const y = plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe'); return running(y, [['undoing', null, () => { for (const r of y.lines) if (r.doneBy === 'tonatiuh' && r.result === 'outcome' && r.before !== r.after) r.result = 'undone'; }]], () => 'se regresó todo', 'undone'); },
    revertPlan: ({ p, b }) => { const y = plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe'); if (!y.can.includes('revert')) not(409, 'not_can', 'No quedó nada por regresar'); if (!b.confirmed) not(428, 'confirm_missing', 'Regresar puede cortar el puerto'); return running(y, [['undoing', null, () => { for (const r of y.lines) if (r.doneBy === 'tonatiuh' && r.when) r.result = 'undone'; }]], () => 'se regresó todo', 'undone'); },
    acceptPlan: ({ p }) => { const y = plans.get(p.plan) ?? not(404, 'not_found', 'Ese plan no existe'); if (!y.can.includes('acceptPlan')) not(409, 'closed', 'Ya se dio por bueno'); y.closed = new Date().toISOString(); offers(y); emit('plan', y); return y; },
    panels: ({ sess }) => panelsMy(sess),
    createPanel: ({ b, sess }) => { const m = panelsMy(sess); if (m.panels.length >= 12) not(409, 'limit', 'A lo más 12 paneles'); piecesChecks(b.pieces); const x = { id: randomUUID(), revision: 1, name: b.name, pieces: b.pieces, scene: b.scene ?? null }; m.panels.push(x); emit('inventory', { object: 'panel', id: x.id, revision: 1 }); return x; },
    sortPanels: ({ b, sess }) => { const m = panelsMy(sess); if (b.order.length !== m.panels.length || !m.panels.every((p) => b.order.includes(p.id))) not(400, 'order', 'El orden debe traer todos tus paneles, cada uno una vez'); m.panels.sort((x, y) => b.order.indexOf(x.id) - b.order.indexOf(y.id)); m.opens = b.opens; emit('inventory', { object: 'panel', id: 'order', revision: 1 }); return m; },
    savePanel: ({ p, b, sess }) => { const x = panelsMy(sess).panels.find((y) => y.id === p.panel) ?? not(404, 'not_found', 'Ese panel no existe'); if (b.revision !== x.revision) not(409, 'revision', 'Otra pantalla guardó ese panel: se muestra lo último', { current: x }); piecesChecks(b.pieces); Object.assign(x, { name: b.name, pieces: b.pieces, scene: b.scene ?? null, revision: x.revision + 1 }); emit('inventory', { object: 'panel', id: x.id, revision: x.revision }); return x; },
    deletePanel: ({ p, sess }) => { const m = panelsMy(sess), i = m.panels.findIndex((y) => y.id === p.panel); if (i < 0) not(404, 'not_found', 'Ese panel no existe'); m.panels.splice(i, 1); if (m.opens === p.panel) m.opens = null; for (const k of walls) if (k.panel === p.panel) k.panel = null; emit('inventory', { object: 'panel', id: p.panel, revision: 1 }); },
    wallPanel: () => ({ panel: structuredClone(panelsMy({ user: 'admin' }).panels.find((x) => x.id === walls[0]?.panel) ?? null) }),
    setWallPanel: ({ p, b, sess }) => { const k = walls.find((x) => x.id === p.key) ?? not(404, 'not_found', 'No existe'); if (b.panel && !panelsMy(sess).panels.some((x) => x.id === b.panel)) not(404, 'not_found', 'Ese panel no existe'); k.panel = b.panel; emit('inventory', { object: 'panel', id: b.panel ?? 'wall', revision: 1 }); },
    scheduledChanges: () => ({ data: scheduledChanges, timezone: TIMEZONE, max: 20 }),
    simulateScheduledChange: ({ q }) => { const x = portOf(q.get('port')); return hourSimulates(x, { type: q.get('type'), date: q.get('date'), hour: q.get('hour'), days: q.get('days')?.split(',') }); },
    scheduleChange: ({ b, sess }) => {
      const x = portOf(b.port), s = hourSimulates(x, b.when);
      if (s.whyNot) not(403, 'port', s.whyNot);
      if (!s.next.length) not(400, 'when', 'Esa hora ya pasó');
      if (scheduledChanges.some((p) => p.active && p.action === b.action && p.port === b.port && JSON.stringify(p.when) === JSON.stringify(b.when))) not(409, 'same', 'Ya hay una igual');
      if (s.warning && !b.confirmed) not(428, 'confirm_missing', s.warning);
      const p = { id: randomUUID(), ...(b.switch ? { switch: b.switch } : {}), action: b.action, port: b.port, value: b.value ?? null, when: b.when, timezone: TIMEZONE, who: sess.user, created: new Date().toISOString(), active: true, next: s.next[0], cancelled: null, last: null, whyNot: null };
      scheduledChanges.unshift(p); emit('scheduledChange', p); return p;
    },
    confirmScheduledChange: ({ p, b }) => { // 1.16
      const x = scheduledChanges.find((y) => y.id === p.scheduledChange) ?? not(404, 'not_found', 'Ese cambio programado no existe');
      if (!x.toConfirm) not(409, 'not_pending_confirmation', 'Esa programada no está por confirmar');
      if (x.warning && !b.confirmed) not(428, 'confirm_missing', x.warning);
      const s = hourSimulates(portOf(x.port), x.when);
      Object.assign(x, { toConfirm: false, active: true, next: s.next[0] ?? null }); emit('scheduledChange', x); return x;
    },
    scheduledChangeRuns: ({ p, q }) => { const x = scheduledChanges.find((y) => y.id === p.scheduledChange) ?? not(404, 'not_found', 'Ese cambio programado no existe'); const l = x.last ? [x.last, ...Array.from({ length: 40 }, (_, i) => ({ due: D.ago(60 * 24 * 7 * (i + 2)), when: D.ago(60 * 24 * 7 * (i + 2)), result: i === 1 ? 'failed' : 'done', action: null, reason: i === 1 ? 'El switch no contestó: no se insiste' : 'Se hizo' }))] : [], d = Number(q.get('cursor') ?? 0), n = Number(q.get('limit') ?? 30); return { data: l.slice(d, d + n), next: d + n < l.length ? String(d + n) : null }; },
    cancelScheduledChange: ({ p, sess }) => { const x = scheduledChanges.find((y) => y.id === p.scheduledChange) ?? not(404, 'not_found', 'Ese cambio programado no existe'); if (!x.active) not(409, 'finished', 'Ya acabó o se canceló'); Object.assign(x, { active: false, next: null, cancelled: { who: sess.user, when: new Date().toISOString() } }); emit('scheduledChange', x); },
    reports: () => D.reports(), report: ({ p }) => D.report(p.month) ?? not(404, 'none', 'De ese mes no hay datos'), trends: () => D.trends(),
    // Blocks: like the core, reads the list, refuses before the PIN and only says done if it read it back.
    wifiBlocks: () => ({ state: wifiBlock.state, reason: wifiBlock.state === 'ready' ? null : BLOCK_REASON[wifiBlock.state][0], missing: wifiBlock.state === 'not_configured' ? ['key', 'fingerprint', 'untouchables'] : [], read: wifiBlock.state === 'not_configured' || wifiBlock.never ? null : D.ago(wifiBlock.state === 'ready' ? 0 : 95), blocked: wifiBlock.state === 'not_configured' || wifiBlock.never ? null : blocked, untouchables: wifiBlock.state === 'not_configured' ? null : D.untouchables, perHour: { max: 5, remain: wifiBlock.remain, free: wifiBlock.remain ? null : D.ago(-22) },
      notices: BLOCK_NOTICES.map((x) => x[0]), inProgress: changesB.find((x) => x.phase === 'in_progress') ?? null, last: null, texts: { ...(wifiBlock.state === 'ready' ? {} : { reason: { key: BLOCK_REASON[wifiBlock.state][1], data: {} } }), ...Object.fromEntries(BLOCK_NOTICES.map((x, i) => [`notices.${i}`, { key: x[1], data: x[2] ?? {} }])) } }),
    canBlock: ({ p }) => {
      const m = decodeURIComponent(p.mac), q = macB(m), d = byWhereB(m), l = noticesB(m), n = noB(m);
      return { mac: m, name: q.name, device: q.device, privateMac: q.privateMac, ...d, blocked: wifiBlock.state === 'ready' ? blocked.some((x) => x.mac === m) : null, can: !n, whyNot: n?.[0] ?? null, notices: n ? [] : l.map((x) => x[0]), texts: { ...(n ? { whyNot: { key: n[1], data: n[2] ?? {} } } : {}), ...Object.fromEntries(n ? [] : l.map((x, i) => [`notices.${i}`, { key: x[1], data: x[2] ?? {} }])) } };
    },
    changeWifiBlock: ({ b, sess }) => {
      const m = b.mac, q = b.action === 'unblock' ? { name: blocked.find((x) => x.mac === m)?.name ?? null } : macB(m), n = b.action === 'block' ? noB(m) : null;
      if (wifiBlock.state === 'not_configured') not(503, 'not_configured', 'Bloquear en el Wi-Fi no está configurado en el ejecutor');
      if (n) not(403, 'untouchable', n[0]);
      if (wifiBlock.name || (b.name ?? null) !== q.name) { const current = wifiBlock.name ?? q.name; if (current !== b.name) { if (wifiBlock.name) for (const c of D.clients) if (c.mac === m) c.name = current; wifiBlock.name = null; not(409, 'name', 'Su nombre ya no es ese: vuelve a mirar a quién es', { current }); } }
      if (b.action === 'block' && !b.reason?.trim()) not(400, 'reason', 'Motivo: de 1 a 100 caracteres, sin caracteres de control');
      if (!b.confirmed) not(428, 'confirm_missing', `Confirma que es ${m}: se queda sin este Wi-Fi`, { name: q.name, mac: m, notices: noticesB(m).map((x) => x[0]) });
      if (b.action === 'block' && !wifiBlock.remain) not(429, 'limit', 'A lo más 5 bloqueos por hora; el siguiente, más tarde');
      const x = { id: randomUUID(), action: b.action, mac: m, name: q.name, phase: 'in_progress', step: 'connecting', outcome: null, session: null, detail: '', start: new Date().toISOString(), end: null, durationS: 20, who: sess.user };
      changesB.push(x); emit('wifiBlock', x);
      const archive = structuredClone(x);
      setTimeout(() => { x.step = 'writing'; emit('wifiBlock', x); }, lasts / 2).unref();
      setTimeout(() => {
        const doubt = wifiBlock.review, blocks = b.action === 'block';
        if (!doubt && blocks) { blocked.unshift({ mac: m, name: q.name, device: q.device ?? null, privateMac: q.privateMac ?? false, type: 'manual', brand: 'Tonatiuh-0197a001', who: sess.user, since: new Date().toISOString(), reason: b.reason, can: true, whyNot: null }); wifiBlock.remain--; }
        if (!doubt && !blocks) blocked.splice(blocked.findIndex((y) => y.mac === m), 1);
        const [t, c] = doubt ? ['Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista', 'unknown'] : blocks ? ['Bloqueado: está en la lista del controlador', 'blocked'] : ['Desbloqueado: ya no está en la lista del controlador', 'free'];
        Object.assign(x, { phase: doubt ? 'review' : 'done', step: null, outcome: doubt ? 'unknown' : blocks ? 'blocked' : 'free', session: blocks ? 'requested' : 'not_applicable', detail: t, end: new Date().toISOString(), texts: { detail: { key: `block.detail.${c}`, data: {} } } });
        emit('wifiBlock', x); emit('inventory', { object: 'blocks', id: m, revision: 1 });
      }, lasts).unref();
      return archive;
    },
    wifiBlockChange: ({ p }) => changesB.find((x) => x.id === p.change) ?? not(404, 'not_found', 'Ese cambio no existe'),
    labels: () => { const m = new Map(); for (const x of e.devices) if (x.stage === 'in_use') for (const t of x.labels ?? []) { const k = t.toLowerCase(), y = m.get(k) ?? { label: t, devices: 0 }; y.devices++; m.set(k, y); } return [...m.values()].sort((a, b) => a.label.localeCompare(b.label)); },
    versions: ({ p, q }) => { eq(p.device); const v = D.versions(p.device), d = Number(q?.get('cursor') ?? 0); return { ...v, data: v.data.slice(d, d + 50), next: d + 50 < v.data.length ? String(d + 50) : null }; },
    audit: () => audits,
    silenceFinding: ({ p, b, sess }) => { const h = audits[0].findings.find((x) => x.id === p.finding) ?? not(404, 'not_found', 'Ese hallazgo no existe'); h.silenced = { reason: b.reason, who: sess.user, when: new Date().toISOString() }; emit('inventory', { object: 'audit', id: p.device, revision: 1 }); },
    unsilenceFinding: ({ p }) => { const h = audits[0].findings.find((x) => x.id === p.finding) ?? not(404, 'not_found', 'Ese hallazgo no existe'); h.silenced = null; emit('inventory', { object: 'audit', id: p.device, revision: 1 }); },
    timeline: ({ q }) => {
      const all = D.line().filter((c) => ['device', 'who', 'type'].every((k) => !q.get(k) || c[k] === q.get(k)) && (!q.get('since') || (c.until ?? c.when) >= q.get('since')) && (!q.get('until') || c.when <= q.get('until')) && (!q.get('q') || JSON.stringify(c).toLowerCase().includes(q.get('q').toLowerCase())));
      const d = Number(q.get('cursor') ?? 0), n = Number(q.get('limit') ?? 100);
      return { data: all.slice(d, d + n), next: d + n < all.length ? String(d + n) : null, comparableSince: D.ago(60 * 24 * 180), options: { devices: ['switch', 'ewc'], who: ['admin', 'operador'], types: ['action', 'plan', 'session', 'lines', 'saved', 'inventory', 'effect', 'version'] } };
    },
    bambuLight: async ({ b, sess }) => { await task('light', D.uid(11), eq(D.uid(11)).name, sess.user, () => ({}), () => ({ text: b.on ? 'on' : 'off', key: b.on ? 'task.light.on' : 'task.light.off' })); },
    takeBackup: ({ p, sess }) => { const r = e.backups.find((x) => x.device === p.device) ?? not(404, 'not_found', 'No existe'); return task('backup', p.device, r.name, sess.user, () => { const fresh = { id: '20261129-180000', type: 'text', bytes: 6411, taken: D.ago(0), origin: 'button' }; D.CONFIGS['20261129-180000'] = D.CONFIGS.now; if (!r.backups.some((x) => x.id === fresh.id)) { r.backups.unshift(fresh); return { backup: fresh, new: true }; } return { backup: r.backups[0], new: false }; }, (x) => ({ text: `${x.new ? 'saved' : 'sin cambios desde'} ${x.backup.id}`, key: x.new ? 'task.backup.saved' : 'task.backup.no_changes', data: { backup: x.backup.id } })); },
    uploadBackup: ({ p, b }) => { const x = { id: '20261129-180100', type: 'text', bytes: Math.round(b.base64.length * 0.75), taken: D.ago(0), origin: 'uploaded' }; e.backups.find((r) => r.device === p.device)?.backups.unshift(x); return x; },
    compareBackups: ({ p, q, sess }) => [q.get('a'), q.get('b')].some((x) => x === 'now' || x === 'start') && sess?.role !== 'admin' ? not(403, 'no_permission', 'Pedirle la configuración al equipo es solo de quien administra') : [q.get('a'), q.get('b')].includes('now') ? task('read_config', p.device, e.backups.find((x) => x.device === p.device)?.name ?? p.device, sess.user, () => differences(q.get('a'), q.get('b'), config(q.get('a')), config(q.get('b'))), () => ({ text: 'configuración leída', key: 'task.read' })) : differences(q.get('a'), q.get('b'), config(q.get('a')), config(q.get('b'))),
    comparePorts: ({ q }) => { const c = config(q.get('backup')), one = (p) => { const i = c.indexOf(`interface GigabitEthernet${p.slice(2)}`), f = c.indexOf('!', i); return i < 0 ? [] : c.slice(i, f); }; return differences(q.get('a'), q.get('b'), one(q.get('a')), one(q.get('b'))); },
    viewBackup: ({ p }) => ({ text: config(p.backup).join('\n') }), deleteBackup: ({ p }) => { const r = e.backups.find((x) => x.device === p.device); r.backups = r.backups.filter((x) => x.id !== p.backup); },
    availableActions: () => { // like the executor's Available(): all of them, each once
      const why = (x, a) => x.protected?.blocks.includes(a) ? ['protected', `Protegido: ${x.protected.warning}`, { warning: x.protected.warning }] : a.startsWith('poe_') && !x.poe ? ['no_poe', 'Este puerto no da energía'] : a === 'vlan' && x.trunk ? ['trunk', 'Es troncal: su VLAN de acceso no aplica']
        : a === 'on' && x.state !== 'off' ? ['already_on', 'Ya está prendido'] : a === 'off' && x.state === 'off' ? ['already_off', 'Ya está apagado'] : (a === 'bounce' || a === 'cable_test') && x.state === 'off' ? ['off_port', 'El puerto está apagado']
        : (a === 'poe_off' || a === 'poe_restart') && x.poe?.state === 'off' ? ['poe_already_off', 'La energía ya está apagada'] : a === 'poe_on' && x.poe?.state !== 'off' ? ['poe_already_on', 'La energía ya está prendida'] : null;
      const PORT = ['off', 'on', 'bounce', 'description', 'vlan', 'poe_off', 'poe_on', 'poe_restart', 'cable_test'];
      return [...e.ports.map((x) => ({ port: x.port, actions: PORT.filter((a) => !why(x, a)), warning: warningOf(x), whyNot: null, notApplicable: PORT.flatMap((action) => { const m = why(x, action); return m ? [{ action, reason: m[1], texts: { reason: { key: `action.not_applicable.${m[0]}`, data: m[2] ?? {} } } }] : []; }),
        schedulable: x.protected?.blocks.length || ['Gi0/8', 'Gi0/2'].includes(x.port) ? [] : x.protected ? PORT.filter((a) => ['bounce', 'poe_restart'].includes(a)) : PORT, notSchedulable: x.protected?.blocks.length || ['Gi0/8', 'Gi0/2'].includes(x.port) ? `En ${x.port} no se programa nada: está protegido` : null, limited: why(x, 'cable_test') ? [] : [{ action: 'cable_test', state: 'unchecked', reason: 'No se sabe si el switch permite «Probar cable»: necesita ccdTdrIfAction en su vista de escritura', texts: { reason: { key: 'action.limited.unchecked', data: { action: 'cable_test', view: 'ccdTdrIfAction' } } } }] })), { port: null, actions: ['save'], warning: null, whyNot: null, notApplicable: [], limited: [], schedulable: [], notSchedulable: 'Guardar no se programa' }];
    },
    runAction: ({ b, sess }) => { // like the executor's validate() and Run(), in that order
      if (b.action === 'save' && b.port) not(400, 'port', '«guardar» no lleva puerto');
      const x = e.ports.find((y) => y.port === b.port), poe = b.action.startsWith('poe_');
      if (b.action !== 'save') {
        if (!b.port) not(400, 'port', 'Falta el puerto');
        if (!x) not(400, 'port', 'Puerto inexistente');
        if (x.protected?.blocks.includes(b.action)) not(403, 'protected', `${x.port} está protegido para «${b.action}»: ${x.protected.warning}`);
        if (poe && !x.poe) not(400, 'poe', `${x.port} no tiene PoE`);
        if (b.action === 'description' && !/^[\x20-\x7e]{0,64}$/.test(b.value ?? '')) not(400, 'value', 'Descripción: hasta 64 caracteres ASCII (sin acentos)');
        if (b.action === 'vlan' && x.trunk) not(400, 'trunk', `${x.port} es troncal: su VLAN de acceso no aplica`);
        if (b.action === 'vlan' && !D.sw().vlans.includes(Number(b.value))) not(400, 'value', `La VLAN ${b.value} no existe en el switch`);
        if (warningOf(x) && !b.confirmed) not(428, 'confirm_missing', warningOf(x));
      }
      if ([...actions.values()].some((a) => a.phase === 'in_progress')) { const c = [...actions.values()].find((a) => a.phase === 'in_progress'); not(409, 'busy', `Hay otra acción en curso: ${c.action}${c.port ? ` en ${c.port}` : ''}; le quedan unos 40 s`, { id: c.id, action: c.action, ...(c.port ? { port: c.port } : {}), start: c.start, remainingS: 40 }); }
      const result = () => { // like the executor's readable()
        if (b.action === 'save') return { before: null, after: 'guardada', detail: 'configuración guardada' };
        if (b.action === 'cable_test') { // like the executor: the text in Spanish and the pairs to translate it
          const pairs = [['1-2', 'ok', 12], ['3-6', 'ok', 12], ['4-5', 'open', 7], ['7-8', 'broken', 3]].map(([pins, state, distance]) => ({ pins, state, distance, unit: 'm', isDistance: state === 'ok' ? 'length' : 'failure' }));
          const t = pairs.map((p) => `par ${p.pins} ${p.state}${p.state === 'ok' ? ` (${p.distance} m)` : ` a ${p.distance} m`}`).join(' · '), c = { key: 'action.cable', data: { pairs } };
          return { before: null, after: t, detail: t, texts: { after: c, detail: c } };
        }
        const before = b.action === 'description' ? x.description : b.action === 'vlan' ? String(x.vlan) : poe ? (x.poe.state === 'off' ? 'off' : 'on') : x.state === 'off' ? 'off' : 'up';
        const after = { off: 'off', on: 'up', bounce: 'up', poe_restart: 'on', poe_off: 'off', poe_on: 'on' }[b.action] ?? String(b.value);
        const st = (v) => (['up', 'off', 'on', 'no_link'].includes(v) ? { key: `action.state.${v}`, data: {} } : null);
        if (/bounce|restart/.test(b.action)) return { before, after, detail: `restarted: ${after}`, texts: { detail: { key: 'action.restarted', data: { value: st(after) ?? { key: 'action.state.up', data: {} } } } } };
        if (before === after) return { before, after, detail: `it already was: ${after || '(empty)'}`, texts: { detail: st(after) ? { key: 'action.already_set', data: { value: st(after) } } : after ? { key: 'action.already_set_value', data: { value: after } } : { key: 'action.already_set_empty', data: {} } } };
        return { before, after, detail: `${before || '(empty)'} → ${after || '(empty)'}`, texts: { detail: st(before) && st(after) ? { key: 'action.change', data: { before: st(before), after: st(after) } } : !before ? { key: 'action.change_from_empty', data: { after } } : !after ? { key: 'action.change_to_empty', data: { before } } : { key: 'action.change_value', data: { before, after } } } };
      };
      const a = { id: randomUUID(), ...(b.switch ? { switch: b.switch } : {}), action: b.action, port: b.port ?? null, phase: 'in_progress', before: null, after: null, detail: '', start: new Date().toISOString(), end: null, durationS: LASTS[b.action] ?? 3, who: sess?.user ?? 'admin' };
      const response = { ...a }, steps = STEPS[b.action] ?? [];
      actions.set(a.id, a); emit('action', a);
      steps.forEach((step, i) => setTimeout(() => { if (a.phase === 'in_progress') { a.step = step; emit('action', a); } }, (lasts * i) / steps.length + 30).unref());
      setTimeout(() => {
        Object.assign(a, { phase: 'done', ...result(), end: new Date().toISOString() });
        if (b.action === 'description') x.description = b.value;
        if (b.action === 'vlan') x.vlan = Number(b.value);
        if (b.action === 'off') x.state = 'off';
        if (b.action === 'on') x.state = 'up';
        if (b.action === 'poe_off') x.poe = { ...x.poe, state: 'off', watts: 0 };
        if (b.action === 'poe_on') x.poe = { ...x.poe, state: 'searching', watts: 0 };
        delete a.step;
        emit('action', a);
      }, lasts).unref();
      return response;
    },
    actionState: ({ p }) => actions.get(p.action) ?? not(404, 'not_found', 'No existe'),
    listUsers: () => users, createUser: ({ b }) => { if (users.some((x) => x.user === b.user)) not(409, 'already_exists', `Ya hay un usuario «${b.user}»`); const u = { id: randomUUID(), user: b.user, name: b.name, role: b.role, active: b.active ?? true, lastLogin: null }; users.push(u); return u; }, editUser: ({ p, b }) => { const u = users.find((x) => x.id === p.user); const { password: _c, ...r } = b; return Object.assign(u, r); }, deleteUser: ({ p }) => { users.splice(users.findIndex((x) => x.id === p.user), 1); },
    listSessions: () => open, closeSession: ({ p }) => { open.splice(open.findIndex((x) => x.id === p.session), 1); },
    listWallKeys: () => walls, createWallKey: ({ b }) => { const data = { id: randomUUID(), name: b.name, language: b.language ?? 'es', created: new Date().toISOString(), last: null }; walls.push(data); return { key: `pared-${randomUUID()}`, data }; }, revokeWallKey: ({ p }) => { walls.splice(walls.findIndex((x) => x.id === p.key), 1); },
    sources: () => [['switch', 60], ['ewc', 60], ['probes', 30], ['internet', 300], ['syslog', 5], ['computer', 60], ['bambu', 5], ['printer', 600], ['cameras', 60], ['usage', 60], ['host', 60], ['discovery', 60]].map(([id, intervalS]) => (id === 'ewc' && ewcNoData ? { id, state: 'down', lastGood: null, error: 'No contesta por RESTCONF', intervalS } : { id, state: id === 'cameras' ? 'warning' : 'ok', lastGood: D.ago(id === 'cameras' ? 14 : 0), error: id === 'cameras' ? 'Tardó más de 10 s en contestar' : null, intervalS, ...(id === 'probes' && !e.devices.length ? { note: 'El inventario no tiene equipos que vigilar: se mide la puerta de enlace (192.0.2.1)', texts: { note: { key: 'source.probes.gateway', data: { ip: '192.0.2.1' } } } } : {}) })).concat([TPLINK_SOURCE[tplinkSource]()], routerSource ? [{ id: 'tr064', state: 'down', lastGood: D.ago(42), error: 'The device is not responding', texts: { error: { key: 'error.device.not_answering', data: {} } }, intervalS: 60 }] : []),
    about: () => ({ version: '2026.12.02-abc1234def', commit: 'abc1234', contract: api.info.version, memoryMb: 212, cpuPct: 4.1, since: D.ago(60 * 24 * 3), available, ...(release ? { docsBase: example('about').docsBase, deviceReportUrl: example('about').deviceReportUrl } : {}) }), // a development build has no docs or report addresses
    export: ({ sess }) => { const x = example('export'); return { ...x, tonatiuh: { version: '2026.12.02-abc1234def', commit: 'abc1234', contract: api.info.version }, exported: new Date().toISOString(), who: sess.user ?? 'admin', data: { ...x.data, devices: structuredClone(e.devices), scheduledChanges: [...x.data.scheduledChanges, ...scheduledChanges.filter((p) => p.active)] } }; },
    simulateImport: ({ b, q }) => simulate(b, q.get('scheduledChanges') === 'true'),
    import: ({ b }) => { const s = simulate(b.file, !!b.scheduledChanges); if (s.fingerprint !== b.fingerprint) not(409, 'change', 'Algo cambió desde el simulacro: vuelve a simularlo'); if (s.conflicts.length) not(409, 'conflict', `Hay ${s.conflicts.length} conflictos: resuélvelos antes de importar`); apply(b.file, s); imported++; return { added: s.adds.length, changed: s.changes.length, removed: s.removes.length, scheduledChanges: s.withScheduledChanges ? s.scheduledChanges : 0, before: `antes-${new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19)}Z.json`, ...((n) => (largeBefore || n ? { notices: [...(n ? [confirmWarning(n)] : []), ...(largeBefore ? [{ message: 'Lo de antes pasa de 8 MB: se guardó, pero no se podría volver a importar', texts: { message: { key: 'import.warning.previous_too_large', data: { mb: 8 } } } }] : [])] } : {}))([...s.adds, ...s.changes].filter((x) => x.scheduledChange?.enters === 'to_confirm').length) }; },
  };

  const cookie = (c) => /tonatiuh=([^;]+)/.exec(c ?? '')?.[1];
  const server = createServer(async (asks, gives) => {
    const json = (c, d, h = {}) => { gives.writeHead(c, { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store', ...h }); gives.end(d === undefined ? '' : JSON.stringify(d)); };
    const url = new URL(asks.url, 'http://x');
    const chunks = [];
    for await (const t of asks) chunks.push(t);
    const raw = Buffer.concat(chunks), body = raw.toString('utf8');
    if (url.pathname === '/__sim') { const c = JSON.parse(body); if ('silence' in c) silence = c.silence; if ('release' in c) release = c.release; if ('firstRun' in c) Object.assign(firstRun, { pending: c.firstRun, faults: 0, token: null }); if (c.host) host = c.host; if ('badTest' in c) badTest = c.badTest; if (c.noFloorPlan) setLayout({ lot: [0, 0], floors: [] }); if (c.testLasts) testLasts = c.testLasts; if (c.noInventory) e.devices = []; if ('available' in c) available = c.available; if ('largeBefore' in c) largeBefore = c.largeBefore; if ('tplink' in c) tplinkSim = c.tplink; if ('ewcNoData' in c) ewcNoData = c.ewcNoData; if ('nearConnector' in c) nearConnector = c.nearConnector; if (c.tplinkSource) tplinkSource = c.tplinkSource; if (c.importChange) imported++; /* what is saved changed: the dry run's fingerprint no longer holds */ if (c.lasts) lasts = c.lasts; if (c.taskLasts) taskLasts = c.taskLasts; if ('badTask' in c) badTask = c.badTask; if (c.block) Object.assign(wifiBlock, c.block); if ('badPlan' in c) badPlan = c.badPlan; if ('noLive' in c) noLive = c.noLive; if ('switches' in c) switches = c.switches; if ('noControllers' in c) noControllers = c.noControllers; if ('routerSource' in c) routerSource = c.routerSource; if ('readsBasement' in c) readsBasement = c.readsBasement; if ('noCdpBasement' in c) noCdpBasement = c.noCdpBasement; if (c.broker === 'applied') acknowledge(); if (c.repeat_plan) emit('plan', [...plans.values()].at(-1)); if (c.cut_plan) for (const y of plans.values()) if (y.phase === 'in_progress') { Object.assign(y, { phase: 'review', step: null, line: null, end: new Date().toISOString(), detail: 'se cortó a la mitad: revisa el puerto', texts: { detail: { key: 'plan_state.review.cut', data: {} } } }); for (const r of y.lines) if (r.doneBy === 'tonatiuh' && r.when) r.result = 'unknown'; offers(y); emit('plan', y); } for (const x of c.pasted ?? []) pasted.add(x); if (c.port) Object.assign(portOf(c.port.port), c.port); for (const [u, m] of Object.entries(c.panels ?? {})) panels.set(u, { opens: null, max: { panels: 12, pieces: 24, bytes: 65536 }, ...m }); if (c.event) { recent.push([emit(c.event, c.data), Date.now()]); if (recent.length > 50) recent.shift(); } if (c.summary) emit('summary', { ...summary(), ...(c.summary === true ? {} : c.summary) }); if (c.cut) for (const or of listeners) or.destroy(); if (c.revision) e.diagram.revision += 1; if (c.closeSessions) sessions.clear(); if ('fail' in c) fail = c.fail; for (let i = 0; i < (c.burst ?? 0); i++) emit(...burst(i)); return json(200, { n, listeners: listeners.size }); }
    const path = url.pathname.replace(/^\/api\/v1/, ''), op = ops.find((or) => or.m === asks.method && or.re.test(path));
    try {
      if (!op) not(404, 'not_found', 'No existe');
      const id = cookie(asks.headers.cookie), sess = sessions.get(id);
      if (!op['x-roles'].includes('public')) {
        if (!sess) not(401, 'no_session', 'Entra primero');
        if (!op['x-roles'].includes(sess.role)) not(403, 'no_permission', 'Tu rol no puede');
        if (op['x-pin']) { const pin = asks.headers['x-pin']; if (!pin) not(401, 'pin', 'Falta el PIN'); if (pin === '8888') not(423, 'blocked', 'PIN bloqueado 15 minutos'); if (pin === '9999') not(401, 'pin', 'Ese PIN no es'); }
      }
      const b = body && op.operationId !== 'setFloorBackground' ? JSON.parse(body) : {};
      const v = validates.get(op.operationId);
      if (v && !v(b)) not(400, 'shape', `${v.errors[0].instancePath || 'body'}: ${v.errors[0].message}`);
      if (op.operationId === 'login' || op.operationId === 'wallLogin') {
        const role = op.operationId === 'wallLogin' ? (b.key?.startsWith('mala') ? null : 'wall') : { admin: 'admin', lector: 'viewer' }[b.user];
        if (!role || b.password === 'bad') not(401, 'credential', 'Usuario o contraseña incorrectos');
        const fresh = randomUUID(), user = b.user ?? 'wall';
        sessions.set(fresh, { role, user });
        return json(200, session({ role, user }), { 'set-cookie': `__Host-tonatiuh=${fresh}; Path=/; HttpOnly; Secure; SameSite=Strict` });
      }
      if (op.operationId === 'whoAmI') return json(200, session(sess));
      if (op.operationId === 'logout') { sessions.delete(id); gives.writeHead(204); return gives.end(); }
      if (op.operationId === 'ownPreferences') { const before = prefs.get(sess.user)?.language ?? 'es', p = { ...b, language: b.language ?? before }; prefs.set(sess.user, p); return json(200, p); }
      if (op.operationId === 'liveEvents') {
        gives.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-store' });
        const since = Number(asks.headers['last-event-id'] ?? NaN);
        gives.write(': hola\n\n');
        if (Number.isNaN(since)) { const already = Date.now() - 2000; for (const [k, t] of queue) if (recent.some(([id, when]) => id === k && when >= already)) gives.write(t); }
        if (!Number.isNaN(since)) { if (queue.length && queue[0][0] > since + 1) gives.write(`event: inventory\ndata: ${JSON.stringify({ object: 'all', id: '', revision: 0 })}\n\n`); for (const [k, t] of queue) if (k > since) gives.write(t); }
        listeners.add(gives); return gives.on('close', () => listeners.delete(gives));
      }
      if (op.operationId === 'bambuCover') not(404, 'not_found', 'Sin portada');
      if (op.operationId === 'floorBackground') { const f = backgrounds.get(op.re.exec(path).groups.floor) ?? not(404, 'not_found', 'Ese piso no tiene fondo'); gives.writeHead(200, { 'content-type': f.meta.type, 'cache-control': 'private, max-age=31536000, immutable' }); return gives.end(f.bytes); }
      if (op.operationId === 'setFloorBackground') { const floor = op.re.exec(path).groups.floor; return json(200, setBackground(floor, raw)); }
      if (op.operationId === 'exportFloorPlan' || op.operationId === 'exportFloorPlans') { gives.writeHead(200, { 'content-type': 'image/svg+xml' }); return gives.end('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 1000"><rect width="800" height="1000" fill="none" stroke="#888"/></svg>'); }
      if (op.operationId === 'downloadBackup') { const m = op.re.exec(path); gives.writeHead(200, { 'content-type': 'application/octet-stream' }); return gives.end(config(m.groups.backup).join('\n')); }
      if (op.operationId === 'exportAuditLog') { gives.writeHead(200, { 'content-type': 'application/x-ndjson' }); return gives.end(D.auditLog.map((x) => JSON.stringify(x)).join('\n')); }
      if (fail[op.operationId]) not(...fail[op.operationId]);
      const c = Number(Object.keys(op.responses).find((x) => x.startsWith('2')));
      // ?switch= or `switch` in the body: the other switch lends its ports while it answers (the switch handlers await nothing).
      const key = url.searchParams.get('switch') ?? b.switch;
      if (key && key !== 'switch' && !(switches && key === 'sotano')) not(404, 'not_found', `No hay un switch «${key}»`);
      const own = e.ports;
      if (key === 'sotano') e.ports = basement;
      // Like the core: plans and dry run, only on the main one; nothing is sent to a read-only switch.
      if (key === 'sotano' && (op.operationId === 'dryRun' || op.operationId === 'applyPlan')) { e.ports = own; not(409, 'actions_only', ONLY('sotano')[0]); }
      if (key === 'sotano' && readsBasement && (op.operationId === 'runAction' || op.operationId === 'scheduleChange')) { e.ports = own; not(409, 'no_write_access', 'El switch «sotano» solo se lee: el ejecutor no lo tiene configurado para escribir'); }
      if (key === 'sotano' && noCdpBasement && (op.operationId === 'runAction' || op.operationId === 'scheduleChange')) { e.ports = own; not(503, 'executor', NO_CDP[0]); }
      let r;
      try { r = op.operationId in H ? await H[op.operationId]({ p: op.re.exec(path).groups ?? {}, q: url.searchParams, b, sess, pin: asks.headers['x-pin'] ?? null }) : c === 204 ? undefined : example(op.operationId); } finally { e.ports = own; }
      if (key === 'sotano' && op.operationId === 'portTemplates') for (const x of r.templates) Object.assign(x, { whyNot: ONLY('sotano')[0], texts: { ...x.texts, whyNot: ONLY('sotano')[1] } });
      if (key === 'sotano' && readsBasement && op.operationId === 'availableActions') r = r.filter((x) => x.port !== null).map((x) => ({ ...x, actions: [], whyNot: READS[0], schedulable: [], notSchedulable: READS[0], texts: { whyNot: READS[1] } }));
      if (key === 'sotano' && noCdpBasement && op.operationId === 'availableActions') r = r.map((x) => ({ ...x, actions: [], whyNot: NO_CDP[0], schedulable: [], notSchedulable: NO_CDP[0], texts: { whyNot: NO_CDP[1] } }));
      if (r === undefined) { gives.writeHead(204); return gives.end(); }
      json(c, r);
    } catch (f) {
      if (!(f instanceof Failure)) console.error(f);
      json(f.c ?? 500, { code: f.code ?? 'internal', message: f.message, ...(f.detail ? { detail: f.detail } : {}), ...(f.texts ? { texts: f.texts } : {}), requestId: randomUUID() });
    }
  });
  const session = (x) => ({ user: x.user, role: x.role, expires: new Date(Date.now() + 432e5).toISOString(), preferences: prefs.get(x.user) ?? { theme: 'gold', level: 'auto', reduceMotion: false, language: 'es' } });
  const clock = [
    setInterval(() => emit('heartbeat', { when: new Date().toISOString() }), 15000),
    setInterval(() => { if (silence) return; for (const p of e.ports) if (p.state === 'up') { p.inBps = Math.round(p.inBps * (0.8 + Math.random() * 0.42)); p.outBps = Math.round(p.outBps * (0.8 + Math.random() * 0.42)); } emit('traffic', { when: new Date().toISOString(), ports: e.ports.map((p) => ({ port: p.port, inBps: p.inBps, outBps: p.outBps })) }); const r = summary(); r.internet = { ...r.internet, latencyMs: 10 + Math.round(Math.random() * 6), downloadUsageBps: e.ports[0].inBps, uploadUsageBps: e.ports[0].outBps }; emit('summary', r); }, 10000),
  ];
  server.on('close', () => clock.forEach(clearInterval));
  return { server, handlers: H, setTplink: (v = true) => { tplinkSim = v; } }; // for the TP-Link device sheet unit test
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const { server } = create();
  server.listen(Number(process.env.PORT || 4010), '127.0.0.1', () => console.log(`simulador en http://127.0.0.1:${server.address().port}/api/v1`));
}
