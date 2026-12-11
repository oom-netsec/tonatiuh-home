// An invented house, richer than the contract's examples. Nothing is real: documentation IPs (192.0.2.x) and documentation MACs (00:00:5e:00:53).
export const NOW = Date.now();
export const ago = (min) => new Date(NOW - min * 60000).toISOString();
export const uid = (n) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;
export const mac = (n) => `00:00:5e:00:53:${n.toString(16).padStart(2, '0')}`;
let s = 11;
export const random = () => ((s = (s * 1664525 + 1013904223) >>> 0) / 2 ** 32);
const between = (a, b) => Math.round(a + random() * (b - a));

// n, name, type, floor, x, y, where, state, extra
const LIST = [
  [1, 'Módem', 'modem', 'pb', 60, 560, 'Gi0/8', 'ok'],
  [2, 'Switch', 'switch', 'pb', 560, 300, 'Gi0/16', 'ok'],
  [3, 'AP Norte', 'ap', 'pb', 250, 380, 'Gi0/9', 'ok'],
  [4, 'AP Centro', 'ap', 'pb', 250, 800, 'Gi0/10', 'ok'],
  [5, 'AP Sur', 'ap', 'p1', 200, 600, 'Gi0/11', 'ok'],
  [6, 'AP Azotea', 'ap', 'p1', 500, 900, 'Gi0/12', 'ok'],
  [7, 'Servidor Tonatiuh', 'server', 'pb', 700, 300, 'Gi0/2', 'ok'],
  [8, 'Estación de trabajo', 'computer', 'pb', 620, 450, 'Gi0/3', 'ok'],
  [9, 'Laptop', 'laptop', 'p1', 100, 150, 'AP Norte', 'ok'],
  [10, 'Impresora de tinta', 'printer', 'pb', 100, 300, 'AP Norte', 'ok'],
  [11, 'Impresora 3D', 'printer3d', 'pb', 400, 300, 'AP Norte', 'ok'],
  [12, 'Televisión', 'tv', 'pb', 300, 560, 'Gi0/6', 'ok'],
  [13, 'Consola', 'console', 'pb', 420, 560, 'Gi0/7', 'ok'],
  [14, 'Cámara Entrada', 'camera', 'pb', 250, 980, 'AP Centro', 'ok'],
  [15, 'Cámara Cochera', 'camera', 'pb', 750, 980, 'AP Centro', 'ok'],
  [16, 'Cámara Azotea', 'camera', 'p1', 780, 820, 'AP Azotea', 'warning'],
  [17, 'Grabador de video', 'dvr', 'p1', 600, 500, 'Gi0/5', 'ok'],
  [18, 'Bocina Cocina', 'speaker', 'pb', 650, 800, 'AP Norte', 'ok'],
  [19, 'Bocina Recámara', 'speaker', 'p1', 300, 700, 'AP Sur', 'ok'],
  [20, 'Lavadora', 'washer', 'pb', 700, 500, 'AP Azotea', 'unknown'],
  [21, 'Router TP-Link', 'router', 'pb', 550, 420, 'Gi0/4', 'ok'],
  [22, 'Teléfono A', 'phone', 'p1', 100, 500, 'AP Sur', 'ok'],
  [23, 'Teléfono B', 'phone', 'pb', 400, 700, 'AP Centro', 'ok'],
  [24, 'iPad', 'tablet', 'pb', 300, 650, 'AP Centro', 'ok'],
  [25, 'Sensor de cisterna', 'iot', 'pb', 60, 940, 'AP Centro', 'down'],
  [26, 'Disco de red', 'server', 'pb', 750, 400, 'Gi0/1', 'ok'],
];
const MODEL = { ap: 'EJ-AP1800', switch: 'EJ-3560', camera: 'EJ-CAM2', server: 'EJ-PI4', modem: 'EJ-ONT' };
const FAB = ['Fabricante Ejemplo', 'Norte Electrónica', 'Luz y Señal', 'Obsidiana Labs'];
const WARRANTY = { 2: 24, 4: 0, 8: 400, 10: -90, 14: 61 }, day = (d) => new Date(NOW + d * 864e5).toISOString().slice(0, 10);
export const devices = LIST.map(([n, name, type, floor, x, y, where, state]) => ({
  id: uid(n), name, type, icon: type, vendor: FAB[n % 4], model: MODEL[type] ?? `EJ-${100 + n}`, owner: n % 5 ? 'Casa' : 'Oficina', stage: 'in_use', notes: '',
  state, stateSince: ago(state === 'ok' ? 60 * 24 * (3 + (n % 9)) : state === 'down' ? 47 : 12),
  interfaces: [{ id: uid(100 + n), mac: mac(n), privateMac: type === 'phone', vendor: FAB[n % 4], ip: `192.0.2.${n === 1 ? 1 : 10 + n}`, ipMode: n < 9 ? 'fixed' : n % 2 ? 'reservation' : 'dhcp', expectedIp: n === 16 ? '192.0.2.40' : n < 9 ? `192.0.2.${n === 1 ? 1 : 10 + n}` : null, view: ago(state === 'down' ? 47 : 1), where }],
  location: { floor, x, y, angle: type === 'camera' ? 135 : null, label: null },
  monitoring: { type: 'ping', port: null, quality: type === 'ap', offOnPurpose: ['washer', 'printer3d', 'tv'].includes(type) },
  networkRole: { syslogSender: ['switch', 'ap'].includes(type), presence: type === 'phone' || type === 'tablet', fixedPoint: type === 'camera', ap: type === 'ap' ? name : null, rule: { switch: 'switch', computer: 'computer', printer: 'printer', camera: 'cameras' }[type] ?? null },
  streams: type === 'camera' ? [{ type: 'tapo', channel: null, secret: n === 16 ? 'missing' : 'set' }] : type === 'dvr' ? [1, 2, 3, 4].map((c) => ({ type: 'dahua', channel: c, secret: 'set' })) : [],
  replaces: null, revision: 3,
  serial: n % 3 ? '' : `EJ-SERIE-${n}`, softwareOs: n === 8 ? 'Sistema de ejemplo' : '', softwareVersion: n === 8 ? '11.2' : n === 2 ? '15.2(7)E6' : '', purchase: n % 4 ? '' : '2024-03-15', warranty: WARRANTY[n] === undefined ? '' : day(WARRANTY[n]), warrantyDays: WARRANTY[n] ?? null,
  labels: type === 'camera' ? ['Vigilancia', ...(n === 14 ? ['entrada'] : [])] : n === 17 ? ['vigilancia'] : n === 24 ? ['Sala', 'préstamo'] : [],
  documents: n === 2 ? [{ title: 'Manual', type: 'link', value: 'https://example.com/manual.pdf' }, { title: 'Dónde está la factura', type: 'note', value: 'En la carpeta azul.\nSegundo cajón.' }] : [],
  softwareReading: n === 2 ? { os: 'IOS', version: '15.2(7)E7', serial: 'EJ-SERIE-LEIDA', model: 'EJ-3560', source: 'snmp', first: ago(60 * 24 * 9), last: ago(125) } : type === 'ap' ? { os: null, version: '17.15.6', serial: null, model: 'EJ-AP1800', source: 'restconf', first: ago(60 * 24 * 30), last: ago(200) } : null,
}));
devices.push({ ...structuredClone(devices[13]), id: uid(27), name: 'Cámara anterior', stage: 'retired', state: 'unknown', interfaces: [{ ...devices[13].interfaces[0], id: uid(127), mac: mac(27), ip: null, view: ago(60 * 24 * 40) }], streams: [] });
devices.push({ ...structuredClone(devices[24]), id: uid(28), name: 'Foco del pasillo', type: 'iot', icon: 'iot', stage: 'approved', state: 'ok', location: null, interfaces: [{ ...devices[24].interfaces[0], id: uid(128), mac: mac(28), ip: '192.0.2.77', view: ago(2), where: 'AP Sur' }] });

const byName = Object.fromEntries(devices.map((e) => [e.name, e]));
const aps = ['AP Norte', 'AP Centro', 'AP Sur', 'AP Azotea'];
let en = 200;
export const links = devices.filter((e) => e.stage === 'in_use' && e.name !== 'Switch').map((e) => {
  const d = e.interfaces[0].where, wifi = aps.includes(d);
  return { id: uid(en++), a: { device: e.id, port: null }, b: wifi ? { device: byName[d].id, port: null } : { device: uid(2), port: d }, type: wifi ? 'wifi' : 'cable', origin: e.type === 'ap' || e.type === 'modem' ? 'manual' : 'discovered', mbps: wifi ? [144, 433, 866][e.name.length % 3] : 1000 };
});
const POS = { Módem: [520, 0], Switch: [520, 170], 'AP Norte': [0, 360], 'AP Centro': [470, 360], 'AP Sur': [940, 360], 'AP Azotea': [1410, 360], 'Servidor Tonatiuh': [820, 90], 'Estación de trabajo': [820, 170], 'Disco de red': [820, 10], Televisión: [220, 90], Consola: [220, 170], 'Grabador de video': [220, 10], 'Router TP-Link': [1080, 170] };
const children = {};
export const diagram = {
  id: 'main', title: 'Red de la casa',
  nodes: devices.filter((e) => e.stage === 'in_use' && e.type !== 'phone' && e.type !== 'tablet').map((e) => { // 1.20: the phones and the tablet go in «Dispositivos comunes»
    if (POS[e.name]) return { device: e.id, x: POS[e.name][0], y: POS[e.name][1], group: null };
    const d = e.interfaces[0].where, k = (children[d] = (children[d] ?? -1) + 1), b = POS[d] ?? [0, 0];
    return { device: e.id, x: b[0] - 80 + (k % 2) * 225, y: b[1] + 140 + Math.floor(k / 2) * 80, group: null };
  }),
  groups: [{ id: uid(60), title: 'Núcleo', color: '#B88A2B', x: 180, y: -50, width: 880, height: 310 }],
  links: [], revision: 7,
};
for (const n of diagram.nodes) if (n.y < 250 && n.x < 1000 && n.x > 180) n.group = uid(60);

const PORTS = { 'Gi0/1': 'Disco de red', 'Gi0/2': 'Servidor', 'Gi0/3': 'Estación de trabajo', 'Gi0/4': 'Router TP-Link', 'Gi0/5': 'Grabador', 'Gi0/6': 'Televisión', 'Gi0/7': 'Consola', 'Gi0/8': 'Módem', 'Gi0/9': 'AP Norte', 'Gi0/10': 'AP Centro', 'Gi0/11': 'AP Sur', 'Gi0/12': 'AP Azotea', 'Gi0/13': '', 'Gi0/14': '', 'Gi0/15': '', 'Gi0/16': 'Reserva' };
const BPS = [38e6, 4e6, 12e6, 0.4e6, 9e6, 22e6, 0.1e6, 3e6, 6e6, 18e6, 8e6, 2e6];
export const ports = Object.entries(PORTS).map(([port, description], i) => {
  const n = i + 1, up = n <= 12, eq = devices.find((e) => e.interfaces[0].where === port);
  return {
    port, description, state: up ? 'up' : n === 16 ? 'off' : 'down', mbps: n === 7 ? 100 : up ? 1000 : 0, duplex: 'full', vlan: 1, trunk: n === 4,
    inBps: up ? BPS[i] : 0, outBps: up ? BPS[(i + 3) % 12] : 0, errors: n === 7 ? 14 : 0, discards: n === 10 ? 231 : 0,
    poe: n >= 9 && n <= 12 ? { state: 'delivering', class: 4, watts: [9.5, 11.2, 9.8, 8.1][n - 9] } : n <= 8 ? { state: 'searching', class: 0, watts: 0 } : null,
    neighbor: n >= 9 && n <= 12 ? { via: 'cdp', name: description, port: 'Gi0', platform: 'EJ-AP1800' } : null,
    macs: eq ? [{ mac: eq.interfaces[0].mac, device: eq.id, ip: eq.interfaces[0].ip }] : [], changedAgoS: n === 7 ? 5400 : 86400 * (n + 2),
    protected: n === 8 ? { blocks: [], warning: 'Es el módem: apagarlo deja a la casa sin internet.' } : n === 2 ? { blocks: ['off', 'bounce', 'vlan'], warning: 'Puerto protegido: desde aquí se administra la red.' } : null,
    slow: n === 7,
  };
});
/** Another switch, with port names that are not Gi…: only with `switches` in /__sim. Po1 is the link to the main one. */
const free = (port, description, i, extra = {}) => ({ port, description, state: 'up', mbps: 100, duplex: 'full', vlan: 1, trunk: false, inBps: [2e6, 0.5e6, 7e6, 30e6][i], outBps: [1e6, 0.2e6, 3e6, 25e6][i], errors: 0, discards: 0, poe: null, neighbor: null, macs: [], changedAgoS: 86400 * (i + 1), protected: null, slow: false, ...extra });
export const basementPorts = [free('Fa0/1', 'Lavadora', 0), free('Fa0/2', 'Bomba', 1), free('Te1/1/1', 'Respaldo', 2, { state: null, mbps: null }), free('Po1', 'Enlace al switch', 3, { trunk: true, vlan: null, mbps: 1000, neighbor: { name: 'Switch', port: 'Gi0/2', platform: 'cisco WS-C3560' }, protected: { blocks: ['off', 'bounce', 'vlan', 'description'], warning: 'Enlace con Switch' } })];
export const sw = () => ({ temperature: 48, cpu: 11, poeUsedW: 38.6, poeBudgetW: 240, uptimeS: 20304000, stpChanges: 3, unsaved: false, vlans: [1, 20], ports, read: ago(0), error: null });

// 1.17: RSSI ≥ −67 good, down to −75 fair; SNR ≥ 25 good, from 15 fair. The worse one wins.
const level = (v, b, r) => (v == null ? null : v >= b ? 'good' : v >= r ? 'regular' : 'bad');
export const qualityOf = (rssi, snr) => ['bad', 'regular', 'good'].find((x) => x === level(rssi, -67, -75) || x === level(snr, 25, 15)) ?? null;
const wifiOf = (e, i) => ({ mac: e.interfaces[0].mac, device: e.id, name: e.name, ip: e.interfaces[0].ip, ap: e.interfaces[0].where, ssid: 'RedEjemplo', band: i % 3 ? '5 GHz' : '2.4 GHz', channel: i % 3 ? [36, 44, 149][i % 3] : [1, 6, 11][i % 3], rssi: -44 - ((i * 7) % 34), snr: 46 - ((i * 5) % 28), mbps: i % 3 ? 866 : 144, since: ago(30 + i * 41), quality: qualityOf(-44 - ((i * 7) % 34), 46 - ((i * 5) % 28)), blockable: true });
export const clients = devices.filter((e) => e.stage === 'in_use' && aps.includes(e.interfaces[0].where) && e.type !== 'ap' && e.state !== 'down').map(wifiOf);
clients.push({ ...clients[0], mac: mac(90), device: null, name: null, ip: '192.0.2.88', ap: 'AP Sur', ssid: null, band: null, channel: null, rssi: null, snr: null, mbps: null, quality: null, since: ago(6) }); // just arrived: nothing measured yet
export const apList = aps.map((name, i) => ({
  name, device: byName[name].id, model: 'EJ-AP1800', ip: byName[name].interfaces[0].ip, clients: clients.filter((c) => c.ap === name).length, averageSignal: [-52, -56, -61, -67][i], quality: ['good', 'good', 'regular', 'regular'][i],
  radios: [{ band: '2.4 GHz', channel: [1, 6, 11, 1][i], widthMhz: 20, on: i !== 3, channelUtilization: [34, 41, 28, 0][i], stations: [2, 3, 1, 0][i], offReason: i === 3 ? 'Apagado a mano' : null }, { band: '5 GHz', channel: [36, 44, 149, 157][i], widthMhz: 80, on: true, channelUtilization: [12, 18, 9, 6][i], stations: [4, 5, 3, 2][i], offReason: null }],
}));
export const internet = { online: true, modem: true, latencyMs: 12, lossPct: 0, downloadMbps: 96, uploadMbps: 98, measuredSpeed: ago(74), downloadUsageBps: 38e6, uploadUsageBps: 4.1e6, outages7d: 2, outages30d: 4, downMinutes7d: 26.5, lastOutage: { start: ago(60 * 31), minutes: 24 } };
export const incidents = [
  { id: ago(60 * 31), start: ago(60 * 31), end: ago(60 * 31 - 24), cause: 'internet', title: 'Se cayó internet', why: 'El módem contestó todo el tiempo y la casa siguió: fue del proveedor.', line: [{ when: ago(60 * 31), text: 'Dejó de contestar internet', source: 'internet' }, { when: ago(60 * 31 - 3), text: 'El módem sigue contestando en 1 ms', source: 'internet' }, { when: ago(60 * 31 - 24), text: 'Volvió internet', source: 'internet' }] },
  { id: ago(60 * 66), start: ago(60 * 66), end: ago(60 * 66 - 2), cause: 'port', title: 'Se cayó solo el puerto Gi0/7', why: 'El resto del switch siguió con enlace.', line: [{ when: ago(60 * 66), text: 'Gi0/7 abajo', source: 'switch' }, { when: ago(60 * 66 - 2), text: 'Gi0/7 arriba a 100 Mb/s', source: 'switch' }] },
  { id: ago(60 * 130), start: ago(60 * 130), end: ago(60 * 130 - 41), cause: 'light', title: 'Se fue la luz', why: 'Cayeron a la vez el switch, los AP y el módem.', line: [{ when: ago(60 * 130), text: 'Nada contesta', source: 'internet' }, { when: ago(60 * 130 - 41), text: 'Arrancó el switch', source: 'syslog' }] },
];
export const presence = ['Teléfono A', 'Teléfono B', 'iPad'].map((n, i) => ({ device: byName[n].id, name: n, atHome: i !== 1, floor: i === 1 ? null : byName[n].location.floor, where: i === 1 ? 'Fuera' : byName[n].interfaces[0].where, view: ago(i === 1 ? 192 : i === 2 ? 1700 : 1) })).map((x) => (x.name === 'iPad' ? { ...x, atHome: false, floor: null, where: 'Fuera' } : x));
export const summary = () => ({
  state: 'warning', internet, problems: devices.filter((e) => e.stage === 'in_use' && ['down', 'warning'].includes(e.state)).length, toReview: health.filter((h) => h.level !== 'info').length, unknownToday: 1, clients: clients.length, presence, devices: devices.filter((e) => e.stage !== 'retired').map((e) => ({ id: e.id, state: e.state })),
  traffic: links.map((l) => { const p = ports.find((x) => x.port === l.b.port); return { link: l.id, inBps: p ? p.inBps : between(1e4, 6e6), outBps: p ? p.outBps : between(1e4, 2e6) }; }),
  lastOutage: incidents[0],
});
export const series = (key, unit, hours, base, amp, over) => {
  const n = Math.min(144, hours * 6), step = (hours * 60) / n;
  return { key, unit, perHour: hours > 48, points: Array.from({ length: n + 1 }, (_, i) => {
    const t = NOW - (n - i) * step * 60000, h = new Date(t).getUTCHours() + i / 60;
    let v = base + amp * (Math.sin((h / 24) * 2 * Math.PI) + 0.5 * Math.sin(i / 3.1) + (random() - 0.5) * 0.8);
    if (over && i % 47 === 30) v += amp * over;
    v = Math.round(v * 10) / 10;
    if (base > 0) v = Math.max(0, v);
    return { t: new Date(t).toISOString(), v: i > n * 0.62 && i < n * 0.65 ? null : v, min: base < 0 ? v - 4 : Math.round(v * 8) / 10, max: base < 0 ? v + 4 : Math.round(v * 12) / 10 };
  }) };
};

const base = ['!', 'version 15.2', 'service timestamps log datetime msec localtime', 'no service password-encryption', '!', 'hostname SW-EJEMPLO', '!', 'logging buffered 16384', 'no logging console', 'enable secret ‹hidden 3fa1›', '!', 'clock timezone CST -6 0', 'system mtu routing 1500', 'ip routing', 'ip domain-name ejemplo.lan', '!', 'spanning-tree mode rapid-pvst', 'spanning-tree extend system-id', '!', 'vlan internal allocation policy ascending', '!'];
for (const [p, n] of Object.entries(PORTS)) base.push(`interface GigabitEthernet${p.slice(2)}`, ...(n ? [` description ${n.normalize('NFD').replace(/[^\x20-\x7e]/g, '')}`] : []), ' switchport access vlan 1', ' switchport mode access', ...(p === 'Gi0/16' ? [' shutdown'] : []), ' spanning-tree portfast', '!');
base.push('interface Vlan1', ' ip address 192.0.2.12 255.255.255.0', ' no ip route-cache', '!', 'ip default-gateway 192.0.2.1', 'ip http server', 'ip http secure-server', '!', 'logging trap informational', 'logging host 192.0.2.17', 'snmp-server view LIMITADA iso excluded', 'snmp-server view LIMITADA 1.3.6.1.2.1.31 included', 'snmp-server group LECTURA v3 priv read LIMITADA', '!', 'line con 0', ' logging synchronous', 'line vty 0 4', ' login local', ' transport input ssh', 'line vty 5 15', ' login local', ' transport input ssh', '!', 'ntp server 192.0.2.1', 'end');
export const CONFIGS = {
  '20261129-120003': base,
  '20261122-120004': base.map((l) => (l === ' description Televisin' ? ' description TV vieja' : l === 'no logging console' ? 'logging console' : l)).filter((l) => l !== 'ip routing'),
  '20261115-120002': base.map((l) => (l === 'hostname SW-EJEMPLO' ? 'hostname SWITCH' : l)).filter((l) => !l.includes('snmp-server view')),
};
CONFIGS.now = [...base]; CONFIGS.now[CONFIGS.now.indexOf('logging trap informational')] = 'logging trap warnings'; CONFIGS.now.splice(CONFIGS.now.indexOf('ntp server 192.0.2.1'), 0, 'ntp source Vlan1');
CONFIGS.start = base;

export const backups = [
  { device: 'switch', name: 'Switch', automatic: true, start: true, backups: ['20261129-120003', '20261122-120004', '20261115-120002'].map((id, i) => ({ id, type: 'text', bytes: 6404 - i * 61, taken: ago(i * 10080 + 6), origin: i ? 'weekly' : 'button' })) },
  { device: 'wifi', name: 'Controlador Wi-Fi', automatic: true, start: false, backups: [{ id: '20261129-120101', type: 'text', bytes: 24120, taken: ago(8), origin: 'weekly' }] },
  { device: 'router', name: 'Router TP-Link', automatic: false, start: false, backups: [{ id: '20261018-090000', type: 'binary', bytes: 9216, taken: ago(60 * 24 * 42), origin: 'uploaded' }] },
];

const act = (n, min, who, what, object, before, after, ok = true, detail = '') => ({ n, when: ago(min), who, since: '192.0.2.60', what, object, before, after, ok, detail, hash: (n * 2654435761 % 2 ** 32).toString(16).padStart(8, '0').repeat(8) });
export const auditLog = [
  act(412, 4, 'admin', 'session.login', null, null, null), act(411, 20, 'admin', 'device.edit', 'Cámara Azotea', 'IP 192.0.2.26', 'IP 192.0.2.40'), act(410, 96, 'lector', 'session.login', null, null, null),
  act(409, 130, 'admin', 'action.bounce', 'Gi0/7', 'up', 'up', true, 'Enlace de vuelta en 6 s'), act(408, 133, 'admin', 'action.bounce', 'Gi0/2', 'up', null, false, 'Puerto protegido'), act(407, 1441, 'admin', 'backup.download', 'Switch 20261122', null, null), act(406, 1500, 'wall', 'session.login', 'Pantalla de la sala', null, null), act(405, 2900, 'admin', 'sesion.failed', null, null, null, false, 'Contraseña incorrecta'),
];
export const days = Array.from({ length: 30 }, (_, i) => { const no = [4, 0, 0, 0, 24, 0, 1, 0, 0, 41][i % 10]; const tel = no > 20 ? no - 3 : no; return { period: new Intl.DateTimeFormat('en-CA', { timeZone: 'UTC' }).format(NOW - i * 864e5), minutes: 1440, noInternet: no, byProvider: tel, atHome: no - tel, availability: Math.round((1 - no / 1440) * 10000) / 100, latencyMs: 11 + (i % 4), downloadMbps: 96 - (i % 5) * 3, uploadMbps: 98 - (i % 3) }; });
export const months = ['2026-11', '2026-10', '2026-09'].map((period, i) => ({ period, minutes: 43200, noInternet: [126, 88, 301][i], byProvider: [101, 80, 260][i], atHome: [25, 8, 41][i], availability: [99.71, 99.8, 99.3][i], latencyMs: 12, downloadMbps: 94, uploadMbps: 97 }));
export const addresses = Array.from({ length: 254 }, (_, k) => {
  const ip = `192.0.2.${k + 1}`, e = devices.find((x) => x.interfaces[0].ip === ip);
  return { ip, device: e?.id ?? null, name: e?.name ?? null, mac: e?.interfaces[0].mac ?? null, mode: e ? e.interfaces[0].ipMode : 'free', view: e ? e.interfaces[0].view : null, difference: e && e.interfaces[0].expectedIp && e.interfaces[0].expectedIp !== ip ? `Se esperaba ${e.interfaces[0].expectedIp}` : null };
});
Object.assign(addresses[60], { mode: 'dhcp', mac: mac(90), view: ago(6) }); // has a MAC and no device: not free
export const cameras = [
  ...devices.filter((e) => e.type === 'camera' && e.stage === 'in_use').map((e, i) => ({ id: `cam-${i + 1}-x7`, device: e.id, channel: 1, name: e.name, location: e.location, state: e.state, codec: 'h264', lastImage: ago(e.state === 'ok' ? 0 : 12) })),
  ...['Patio', 'Pasillo', 'Calle', 'Escalera'].map((n, i) => ({ id: `dvr-${i + 1}-k2`, device: uid(17), channel: i + 1, name: n, location: { floor: 'pb', x: 100 + i * 150, y: 120, angle: 90, label: null }, state: 'ok', codec: i % 2 ? 'h265' : 'h264', lastImage: ago(0) })),
];
export const listPending = [
  { mac: mac(90), privateMac: true, vendor: '', ip: '192.0.2.88', where: 'AP Sur', first: ago(6), last: ago(0) },
  { mac: mac(91), privateMac: false, vendor: 'Luz y Señal', ip: '192.0.2.89', where: 'AP Centro', first: ago(1900), last: ago(3) },
];
export const networkEvents = [
  ['connected', 'Teléfono A', null, 'AP Sur', 3], ['roaming', 'Teléfono A', 'AP Centro', 'AP Sur', 3], ['new_mac', mac(90), null, 'AP Sur', 6], ['disconnected', 'Teléfono B', 'AP Centro', null, 192], ['speed', 'Gi0/7', '1000', '100', 90], ['port', 'Gi0/7', 'down', 'up', 92], ['port', 'Gi0/7', 'up', 'down', 94], ['roaming', 'iPad', 'AP Norte', 'AP Centro', 141], ['poe', 'Gi0/12', '7.2 W', '8.1 W', 260],
].map(([type, who, de, a, m]) => { const x = byName[who]; return { when: ago(m), type, object: x ? x.interfaces[0].mac : who, device: x?.id ?? null, name: x?.name ?? PORTS[who] ?? null, from: de, to: a }; }); // object: the MAC or the port, like the core
for (let i = 0; i < 70; i++) { const x = byName[['Teléfono A', 'iPad', 'Laptop'][i % 3]]; networkEvents.push({ when: ago(300 + i * 37), type: 'roaming', object: x.interfaces[0].mac, device: x.id, name: x.name, from: aps[i % 4], to: aps[(i + 1) % 4] }); }
export const health = [
  // 1.16: the core's limits (series.MaxMACs = 2048, syslogd.ByConfigMinute = 60), with their texts
  { level: 'review', rule: 'mac_limit', object: 'Switch', device: null, what: 'Se llegó al tope de 2048 MACs seguidas: entran las nuevas y salen las vistas hace más tiempo', review: 'Una inundación de MACs en un puerto de orilla, o un equipo que cambia de MAC sin parar', texts: { what: { key: 'finding.mac_limit.what', data: { n: 2048 } }, review: { key: 'finding.mac_limit.review', data: {} } } },
  { level: 'review', rule: 'capped_config', object: 'Syslog', device: null, what: 'Llegaron más de 60 «CONFIG_I» por minuto de un emisor: se descartaron los de más', review: 'Alguien en la red manda mensajes con la IP del switch o del EWC; los cambios de ese minuto pueden faltar en la línea de tiempo', texts: { what: { key: 'finding.config_capped.what', data: { n: 60 } }, review: { key: 'finding.config_capped.review', data: {} } } },
  { level: 'problem', rule: 'down', object: mac(25), device: uid(25), name: 'Sensor de cisterna', what: 'No contesta desde hace 47 minutos', review: 'Su corriente; es el más lejano del AP Centro' },
  { level: 'review', rule: 'slow_port', object: 'Gi0/7', device: uid(13), port: 'Gi0/7', name: 'Consola', what: 'Enlazó a 100 Mb/s y suma 14 errores', review: 'El cable de la consola' },
  { level: 'review', rule: 'different_ip', object: mac(16), device: uid(16), name: 'Cámara Azotea', what: 'Contesta en 192.0.2.26 y se esperaba 192.0.2.40', review: 'La reserva en el módem' },
  { level: 'review', rule: 'discards', object: 'Gi0/10', device: uid(4), port: 'Gi0/10', name: 'AP Centro', what: '231 descartes de salida en 24 horas', review: 'Si coincide con mucho video' },
  { level: 'info', rule: 'off_radio', object: 'Azotea · 2.4 GHz', name: null, device: uid(6), what: 'Radio de 2.4 GHz apagado a mano', review: 'Nada, si fue a propósito' },
];
export const neighbors = { read: ago(22), neighbors: ['Casa vecina', 'RedInvitada', 'OtraRed', 'Local 4', 'Red del parque'].map((ssid, i) => ({ mac: mac(120 + i), ssid, rssi: -58 - i * 6, ap: aps[i % 4], band: i % 2 ? '5 GHz' : '2.4 GHz', channel: [6, 36, 1, 149, 11][i], own: null })), channels: [1, 6, 11, 36, 44, 149].map((channel, i) => ({ band: i < 3 ? '2.4 GHz' : '5 GHz', channel, networks: [4, 10, 3, 2, 1, 3][i], strongest: [-61, -50, -66, -70, -80, -64][i] })), suggestions: [{ ap: 'AP Centro', channel: 6, suggested: 11, load: { 1: 64, 6: 120, 11: 38 } }, { ap: 'AP Norte', channel: 1, suggested: null, load: { 1: 30, 6: 96, 11: 44 } }] };
const ring = (c) => { const ap = byName[c.ap].location, e = devices.find((x) => x.id === c.device); const real = e?.location && e.location.floor === ap.floor ? Math.round(Math.hypot(e.location.x - ap.x, e.location.y - ap.y)) : null; const dd = Math.max(60, Math.round(real ? real * (0.85 + random() * 0.3) : 180 + random() * 220)); return { mac: c.mac, device: c.device, ap: c.ap, dCm: dd, dMinCm: Math.round(dd * 0.75), dMaxCm: Math.round(dd * 1.3), realCm: real }; };
export const rings = clients.filter((c) => c.rssi !== null).map(ring); // no signal, no distance
export const map = { aps: aps.map((a, i) => ({ ap: a, location: byName[a].location, p0: -40 + i, n: 3, source: ['own', 'own', 'home', 'typical'][i] })), rings };
export const revisions = [
  { id: uid(301), when: ago(20), who: 'admin', object: 'device', objectId: uid(16), summary: 'Cambió la IP esperada', before: { expectedIp: '192.0.2.26' }, after: { expectedIp: '192.0.2.40' }, undone: false },
  { id: uid(302), when: ago(4000), who: 'admin', object: 'device', objectId: uid(16), summary: 'Cambió el nombre', before: { name: 'Cámara nueva' }, after: { name: 'Cámara Azotea' }, undone: false },
];

// Wave 2: audit and timeline, synthetic.
const finding = (id, severity, what, why, x = {}) => ({ id, rule: id.split('.')[0], severity, what, why, object: x.port ?? x.block ?? 'todo el equipo', port: null, block: null, lines: [], missing: false, command: [], review: null, template: null, silenced: null, texts: { what: { key: `audit.${id.split('.')[0].toLowerCase()}.title`, data: {} }, why: { key: `audit.${id.split('.')[0].toLowerCase()}.porque`, data: {} } }, ...x });
export const audit = () => [{
  device: 'switch', name: 'Switch 3560-CX', backup: '20261129-120003', taken: ago(60 * 24 * 4), rating: 71, reason: null, reviewed: 22, total: 24, pass: 17, texts: { name: { key: 'backup.device.switch', data: {} } },
  findings: [
    finding('S3', 'high', 'Escritura SNMP sin lista de acceso', 'Cualquiera en la red puede probar esa credencial.', { block: 'snmp-server', object: 'snmp-server', lines: [{ n: 118, text: 'snmp-server group LECTURA v3 priv read LIMITADA' }], review: 'Decide qué equipos pueden preguntar y ponles una lista.' }),
    finding('S8.usuario', 'high', 'Contraseña en claro o reversible', 'Con la configuración en la mano se lee la contraseña.', { object: 'enable', lines: [{ n: 10, text: 'enable secret ‹hidden 3fa1›' }], command: ['configure terminal', 'no enable password', 'end'] }),
    finding('S11.line_con_0', 'medium', 'Una sesión que nunca se cierra sola', 'Con exec-timeout 0 0, una consola abierta se queda abierta.', { block: 'line con 0', object: 'line con 0', lines: [{ n: 131, text: ' logging synchronous' }], command: ['line con 0', 'exec-timeout 10 0'] }),
    finding('S18.Gi0-9', 'medium', 'Portfast sin protección contra lazos', 'Si alguien conecta un switch en ese puerto, no se bloquea.', { port: 'Gi0/9', object: 'Gi0/9', block: 'interface GigabitEthernet0/9', missing: true, template: 'pc' }),
    finding('S20.Gi0-13', 'low', 'Puerto en uso sin descripción, o que no dice quién está', 'Al fallar cuesta saber qué hay del otro lado.', { port: 'Gi0/13', object: 'Gi0/13', missing: true, silenced: { reason: 'es de visitas', who: 'admin', when: ago(60 * 50) } }),
    finding('S23', 'informational', 'Sin registro de comandos', 'De un cambio hecho por consola solo se sabe que hubo uno.', { missing: true }),
  ],
  unknown: [{ rule: 'S15', what: 'Puerto que negocia si es troncal', reason: 'IOS no escribe el valor de fábrica: no se sabe cuál es en este', texts: { what: { key: 'audit.s15.title', data: {} }, reason: { key: 'audit.reason.factory', data: {} } } }, { rule: 'S24', what: 'Lo que corre no es lo que está guardado', reason: 'Hace falta también la configuración de arranque', texts: { what: { key: 'audit.s24.title', data: {} }, reason: { key: 'audit.reason.two_backups', data: {} } } }],
}];
const change = (id, min, type, what, x = {}) => ({ id, when: ago(min), until: null, device: 'switch', lane: 'configuration', type, what, who: null, since: null, port: null, origins: [], candidates: [], unchanged: false, blocks: [], cuts: false, backupA: null, backupB: null, unknown: [], linked: [], ...x, ...(x.origins?.length && x.origins.every((or) => or.type === 'syslog') ? { unchecked: true } : {}) }); // 1.16: only syslog says so
export const line = () => [
  change('view-1', 30, 'version', 'Se vio otra versión en Switch: 15.2(7)E6 → 15.2(7)E7', { lane: 'others', device: 'switch', deviceId: uid(2), until: ago(20), origins: [{ type: 'version', ref: uid(950), when: ago(20) }], unknown: [{ field: 'who', reason: 'Se leyó del equipo, y él no dice quién lo cambió', texts: { reason: { key: 'timeline.reason.version', data: {} } } }] }),
  change('b-1', 35, 'action', 'Bloqueó en el Wi-Fi: Tableta ejemplo', { device: 'ewc', who: 'admin', origins: [{ type: 'action', ref: uid(960), when: ago(35) }], texts: { what: { key: 'timeline.block.block', data: { name: 'Tableta ejemplo' } } } }),
  change('a-1', 40, 'action', 'Reiniciar enlace en Gi0/9', { who: 'admin', since: '192.0.2.60', port: 'Gi0/9', origins: [{ type: 'action', ref: uid(801), when: ago(40) }, { type: 'syslog', ref: 'SYS-5-CONFIG_I', when: ago(40) }], linked: [{ when: ago(39), type: 'effect', port: 'Gi0/9', text: 'Gi0/9: arriba → abajo' }], texts: { what: { key: 'timeline.action', data: { action: 'bounce', port: 'Gi0/9' } } } }),
  change('e-1', 39, 'effect', 'Gi0/9: arriba → abajo', { lane: 'others', port: 'Gi0/9', origins: [{ type: 'event', ref: 'port', when: ago(39) }] }),
  change('p-1', 300, 'plan', 'Para PC en Gi0/13', { who: 'operador', since: '192.0.2.34', port: 'Gi0/13', origins: [{ type: 'plan', ref: uid(802), when: ago(300) }], blocks: [{ block: 'interface GigabitEthernet0/13', rows: [{ t: 'change', a: ' description libre', b: ' description mesa', na: 61, nb: 61 }, { t: 'add', a: null, b: ' spanning-tree bpduguard enable', na: null, nb: 66 }] }], backupA: '20261122-120004', backupB: '20261129-120003', texts: { what: { key: 'timeline.plan', data: { template: { key: 'template.pc.name', data: {} }, port: 'Gi0/13' } } } }),
  change('s-1', 1400, 'session', 'admin tocó la configuración', { who: 'admin', since: '192.0.2.60', unchanged: true, origins: [{ type: 'syslog', ref: 'SYS-5-CONFIG_I', when: ago(1400) }], unknown: [{ field: 'blocks', reason: 'No hubo un respaldo entre medio', texts: { reason: { key: 'timeline.reason.no_backup', data: {} } } }], texts: { what: { key: 'linea.session', data: { who: 'admin' } } } }),
  change('i-1', 2000, 'inventory', 'Se renombró un equipo', { lane: 'others', who: 'admin', origins: [{ type: 'revision', ref: '12', when: ago(2000) }] }),
  change('r-1', 60 * 24 * 11, 'lines', 'Cambió Gi0/6; pudo ser uno de 2', { until: ago(60 * 24 * 4), port: 'Gi0/6', origins: [{ type: 'backup', ref: '20261129-120003', when: ago(60 * 24 * 4) }], candidates: [{ who: 'admin', since: '192.0.2.60', when: ago(60 * 24 * 6) }, { who: null, since: null, when: ago(60 * 24 * 5) }], blocks: [{ block: 'interface GigabitEthernet0/6', rows: [{ t: 'change', a: ' description TV vieja', b: ' description Televisin', na: 40, nb: 40 }, { t: 'remove', a: ' shutdown', b: null, na: 41, nb: null }] }], cuts: true, backupA: '20261122-120004', backupB: '20261129-120003', unknown: [{ field: 'who', reason: 'Hubo varios en ese lapso', texts: { reason: { key: 'timeline.reason.several', data: {} } } }], texts: { what: { key: 'timeline.one_of', data: { what: 'Gi0/6', n: 2 } } } }),
  change('g-1', 60 * 24 * 12, 'saved', 'Se guardó la configuración', { who: 'admin', since: '192.0.2.60', origins: [{ type: 'action', ref: uid(803), when: ago(60 * 24 * 12) }], texts: { what: { key: 'timeline.saved', data: {} } } }),
  ...Array.from({ length: 140 }, (_, k) => change(`v-${k}`, 60 * 24 * (14 + k), 'session', 'Alguien tocó la configuración', { device: k % 3 ? 'switch' : 'ewc', origins: [{ type: 'syslog', ref: 'SYS-5-CONFIG_I', when: ago(60 * 24 * (14 + k)) }], unknown: [{ field: 'who', reason: 'El mensaje del switch no lo dice', texts: { reason: { key: 'timeline.reason.not_stated', data: {} } } }], texts: { what: { key: 'timeline.session_by_someone', data: {} } } })),
];

// Waves 4a and 5, synthetic.
const prog = (n, x) => ({ id: uid(n), value: null, timezone: 'UTC', who: 'admin', created: ago(60 * 24 * 14), active: true, next: null, cancelled: null, last: null, whyNot: null, ...x });
export const scheduledChanges = () => [
  prog(921, { action: 'poe_off', port: 'Gi0/9', when: { type: 'weekly', hour: '23:30', days: ['monday', 'tuesday'] }, next: ago(-60 * 30), last: { due: ago(60 * 24 * 5), when: null, result: 'not_done', action: null, reason: 'A esa hora Tonatiuh no estaba corriendo', texts: { reason: { key: 'scheduled_change.skipped.off', data: {} } } } }),
  prog(922, { action: 'bounce', port: 'Gi0/6', when: { type: 'once', date: ago(-60 * 24 * 3).slice(0, 10), hour: '04:00' }, next: ago(-60 * 24 * 3), whyNot: 'Gi0/6 tiene un plan sin cerrar', texts: { whyNot: { key: 'scheduled_change.skipped.plan', data: { port: 'Gi0/6' } } } }),
  prog(923, { action: 'on', port: 'Gi0/16', when: { type: 'once', date: ago(60 * 24 * 2).slice(0, 10), hour: '08:00' }, active: false, last: { due: ago(60 * 24 * 2), when: ago(60 * 24 * 2), result: 'done', action: uid(811), reason: 'Se hizo', texts: { reason: { key: 'scheduled_change.done', data: {} } } } }),
  // 1.16: came from an import with a warning; waits for the owner to confirm it with a PIN
  prog(925, { action: 'poe_restart', port: 'Gi0/9', when: { type: 'weekly', hour: '05:00', days: ['wednesday'] }, active: false, toConfirm: true, warning: 'Deja sin red a AP Norte y a sus clientes.', next: null }),
  prog(924, { action: 'off', port: 'Gi0/13', when: { type: 'weekly', hour: '01:00', days: ['sunday'] }, active: false, cancelled: { who: 'admin', when: ago(300) } }),
];
const whole = (pct = 100, reason = null, key = null, data = {}) => ({ since: '2026-11-01T00:00:00Z', until: '2026-12-01T00:00:00Z', pct, reason, ...(key ? { texts: { reason: { key, data } } } : {}) });
export const reports = () => [{ month: '2026-12', complete: false, since: '2026-12-01T00:00:00Z' }, { month: '2026-11', complete: true, since: '2026-11-01T00:00:00Z' }];
export const report = (month) => (reports().some((r) => r.month === month) ? {
  month, timezone: 'UTC', since: `${month}-01T00:00:00Z`, until: month === '2026-12' ? ago(0) : '2026-12-01T00:00:00Z', complete: month !== '2026-12',
  days: Array.from({ length: month === '2026-12' ? 31 : 30 }, (_, i) => { const no = i === 8 || i === 9; return { date: `${month}-${String(i + 1).padStart(2, '0')}`, availability: no ? null : 99 + (i % 5) / 5, noInternet: no ? null : (i * 7) % 23 === 0 ? 41 : i % 6 === 0 ? 4 : 0, downloadGb: no ? null : 9 + ((i * 13) % 17), uploadGb: no ? null : 1.4, kwh: no ? null : 0.9 }; }),
  internet: { availability: 99.71, minutes: 40320, noInternet: 126, byProvider: 101, atHome: 25, latencyMs: 12, downloadMbps: 94, uploadMbps: 97, coverage: whole(93, 'Hubo ratos sin medir', 'report.coverage.gaps') },
  outages: { total: 3, list: [{ start: ago(60 * 24 * 9), minutes: 41, from: 'provider' }, { start: ago(60 * 24 * 12), minutes: 25, from: 'home' }, { start: ago(60 * 24 * 20), minutes: 4, from: 'unknown' }], cuts: false, coverage: whole() },
  usage: { downloadGb: 410.5, uploadGb: 60.2, ports: [{ port: 'Gi0/5', name: 'Grabador', gb: 120.4 }, { port: 'Gi0/9', name: 'AP Norte', gb: 88.1 }, { port: 'Gi0/13', name: null, gb: 3.2 }], coverage: whole(), portCoverage: whole(97, 'De eso solo se guardan 30 días', 'report.coverage.pruned', { n: 30 }) },
  power: { kwh: 21.4, coverage: whole() },
  changes: { actions: [{ action: 'bounce', done: 2, failed: 0 }, { action: 'poe_restart', done: 1, failed: 1 }], plans: 1, scheduledChanges: { done: 8, failed: 0, notDone: 1 }, list: [{ when: ago(60 * 24 * 12), what: 'Se guardó la configuración', who: 'admin', type: 'saved', texts: { what: { key: 'timeline.saved', data: {} } } }, { when: ago(60 * 24 * 13), what: 'Alguien tocó la configuración', who: null, type: 'session', texts: { what: { key: 'timeline.session_by_someone', data: {} } } }], cuts: true, inventory: 4, configuration: 3, coverage: whole() },
  health: { incidents: [{ cause: 'internet', total: 2 }, { cause: 'algo_nuevo', total: 1 }], devices: [{ device: uid(13), name: 'Cámara Azotea', outages: 4, minutes: 210 }], coverage: whole() },
  backups: [{ device: 'switch', name: 'Switch 3560-CX', total: 5, last: ago(60 * 24 * 2) }],
} : null);
const measure = (d, h, value, samples, days) => ({ since: ago(60 * 24 * d), until: ago(60 * 24 * h), value, samples, days });
const tend = (id, x) => ({ id, object: 'port', port: null, mac: null, device: null, name: null, rule: 'Los últimos 7 días contra los 21 de antes, por día', unit: 'errores/día', verdict: 'degrades', trust: 'high', since: null, samples: 40000, changes: [], series: null, reason: '', possible: [], review: null, ...x });
export const trends = () => ({ computed: ago(20), data: [
  tend('errores.Gi0-7', { port: 'Gi0/7', name: 'Consola', what: 'errors', before: measure(28, 7, 0.2, 30000, 21), now: measure(7, 0, 45, 10000, 7), since: ago(60 * 24 * 6), reason: 'Pasó de 0.2 a 45 errores/día', possible: ['Cambió el equipo conectado'], review: 'Revisar el cable y el conector, y probar otro puerto', series: { key: 'sw.cpu', hours: 168 } }),
  tend('velocidad.Gi0-6', { port: 'Gi0/6', name: 'Televisión', what: 'speed', unit: 'Mb/s', verdict: 'degrades', trust: 'medium', before: measure(22, 7, 1000, 12, 15), now: measure(7, 0, 100, 4, 7), reason: 'De 1000 a 100 Mb/s; 2 cambios', changes: [{ when: ago(60 * 24 * 3), from: '1000', to: '100' }, { when: ago(60 * 24 * 8), from: null, to: '1000' }] }),
  tend('senal.00-00-5e-00-53-18', { object: 'client', mac: '00:00:5e:00:53:18', device: uid(24), name: 'iPad', what: 'signal', unit: 'dBm', verdict: 'stable', before: measure(28, 7, -58, 900, 21), now: measure(7, 0, -57, 300, 7), reason: 'Sigue parecido: -58 y -57 dBm' }),
], noHistory: [{ object: 'port', port: 'Gi0/9', mac: null, device: null, name: 'AP Norte', what: 'cable', days: 1, missing: 1, reason: 'Hay 1 prueba de cable; hacen falta dos', texts: { reason: { key: 'trend.no_tests', data: { n: 1 } } } }] });

// 4b and the device sheet, synthetic.
export const blocked = () => [
  { mac: mac(94), name: 'Tableta ejemplo', device: null, privateMac: true, type: 'manual', brand: 'Tonatiuh-0197a000', who: 'admin', since: ago(35), reason: 'Se perdió', can: true, whyNot: null },
  { mac: mac(92), name: null, device: null, privateMac: false, type: 'manual', brand: 'puesta en consola', who: null, since: null, reason: null, can: true, whyNot: null },
  { mac: mac(93), name: null, device: null, privateMac: true, type: 'from_controller', brand: '', who: null, since: null, reason: null, can: false, whyNot: 'La excluyó el controlador por su cuenta: él la quita', texts: { whyNot: { key: 'error.block.from_controller', data: {} } } },
];
export const untouchables = [{ mac: mac(24), device: uid(24), name: 'iPad', why: 'Panel de la casa' }, { mac: mac(7), device: uid(7), name: 'Servidor Tonatiuh', why: '' }];
export const versions = (id) => ({
  unreadReason: id === uid(2) || devices.find((e) => e.id === id)?.type === 'ap' ? null : 'Este equipo no se lee solo: se escribe a mano',
  ...(id === uid(2) || devices.find((e) => e.id === id)?.type === 'ap' ? {} : { texts: { unreadReason: { key: 'version.unreadable', data: {} } } }),
  written: { os: null, version: id === uid(2) ? { who: 'admin', when: ago(60 * 24 * 60) } : null, serial: null },
  data: id === uid(2) ? Array.from({ length: 60 }, (_, k) => ({ id: uid(2000 + k), device: id, field: k === 1 ? 'serial' : 'version', before: `15.2(7)E${59 - k}`, after: `15.2(7)E${60 - k}`, when: ago(60 * 24 * (9 * k + 10)), until: ago(60 * 24 * (9 * k + 9)), source: 'snmp' })) : [],
});

// Routers and controllers (GET /network/controllers): what each connector last read. Documentation addresses, null for «not known».
const port = (p, state, mbps, poe) => ({ port: p, state, mbps, poe });
const client = (n, ip, name, o = {}) => ({ mac: mac(n), ip, name, wired: null, ap: null, port: null, band: null, rssi: null, leaseOnly: false, ...o });
export const controllers = () => [
  { connector: 'openwrt', when: ago(1), error: null, data: {
    system: { name: 'main-router', model: 'GL.iNet GL-MT6000', version: 'OpenWrt 24.10.2', uptimeS: 1_296_000 },
    clients: [client(0x61, '192.0.2.61', 'Laptop', { wired: false, band: '5 GHz', rssi: -54 }), client(0x62, '192.0.2.62', 'NAS', { wired: true }), client(0x63, '192.0.2.63', null, { leaseOnly: true })],
    interfaces: [{ name: 'wan', state: 'up', mbps: 1000, inBps: 38_400_000, outBps: 4_100_000, errors: 0 }, { name: 'lan1', state: 'up', mbps: 1000, inBps: 2_100_000, outBps: 31_000_000, errors: 3 }, { name: 'lan2', state: 'down', mbps: null, inBps: null, outBps: null, errors: null }, { name: 'phy0-ap0', state: null, mbps: null, inBps: 900_000, outBps: 6_200_000, errors: null }],
    aps: [], switches: [], wan: { state: 'up', inBps: 38_400_000, outBps: 4_100_000 }, droppedNoMac: 0 } },
  { connector: 'unifi', when: ago(2), error: null, data: {
    system: { name: 'UniFi Network', model: null, version: '9.1.120', uptimeS: null },
    clients: [client(0x71, '192.0.2.71', 'Phone', { wired: false, ap: 'AP Living room', band: '5 GHz', rssi: -61 }), client(0x72, '192.0.2.72', 'TV', { wired: true, port: '3' })],
    interfaces: [], wan: null, droppedNoMac: 1,
    aps: [{ mac: mac(0xa1), name: 'AP Living room', model: 'U6-Lite', clients: 9 }, { mac: mac(0xa2), name: null, model: 'U6-Pro', clients: null }],
    switches: [{ mac: mac(0xb1), name: 'Switch Office', model: 'USW-Lite-8-PoE', ports: [port('1', 'up', 1000, true), port('2', 'up', 100, false), port('3', 'up', 1000, null), port('4', 'down', null, false), port('5', null, null, null)] }] } },
  { connector: 'omada', when: ago(3), error: null, data: {
    system: { name: 'Omada', model: 'OC200', version: '5.15.20', uptimeS: 86_400 },
    clients: [], interfaces: [], wan: null, droppedNoMac: 0,
    aps: [{ mac: mac(0xc1), name: 'EAP Patio', model: 'EAP245', clients: 2 }],
    switches: [{ mac: mac(0xc2), name: 'Omada switch', model: 'TL-SG2008P', ports: null }],
    gateways: [{ mac: mac(0xc3), name: 'Gateway', model: 'ER605' }] } },
  { connector: 'tr064', when: ago(42), error: 'Post "http://192.0.2.1:49000/upnp/control/wlanconfig1": context deadline exceeded', data: {
    system: { name: null, model: 'FRITZ!Box 7590', version: '8.02', uptimeS: 3_600 },
    clients: [client(0x81, '192.0.2.81', 'Tablet', { wired: false })], interfaces: [], aps: [], switches: [], wan: { state: null, inBps: null, outBps: null }, droppedNoMac: 0, unknowns: ['http_clear_text'] } },
  { connector: 'netgear', when: null, error: 'Not answering', data: null },
];
