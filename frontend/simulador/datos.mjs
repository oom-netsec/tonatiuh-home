// Casa inventada, más rica que los ejemplos del contrato. Nada es real: IP de documentación (192.0.2.x) y MAC de documentación (00:00:5e:00:53).
export const AHORA = Date.now();
export const hace = (min) => new Date(AHORA - min * 60000).toISOString();
export const uid = (n) => `0197a000-0000-7000-8000-${String(n).padStart(12, '0')}`;
export const mac = (n) => `00:00:5e:00:53:${n.toString(16).padStart(2, '0')}`;
let s = 11;
export const azar = () => ((s = (s * 1664525 + 1013904223) >>> 0) / 2 ** 32);
const entre = (a, b) => Math.round(a + azar() * (b - a));

// n, nombre, tipo, piso, x, y, dónde, estado, extra
const LISTA = [
  [1, 'Módem', 'modem', 'pb', 60, 560, 'Gi0/1', 'ok'],
  [2, 'Switch', 'switch', 'pb', 560, 300, 'Gi0/16', 'ok'],
  [3, 'AP Norte', 'ap', 'pb', 250, 380, 'Gi0/9', 'ok'],
  [4, 'AP Centro', 'ap', 'pb', 250, 800, 'Gi0/10', 'ok'],
  [5, 'AP Sur', 'ap', 'p1', 200, 600, 'Gi0/11', 'ok'],
  [6, 'AP Azotea', 'ap', 'p1', 500, 900, 'Gi0/12', 'ok'],
  [7, 'Servidor Tonatiuh', 'servidor', 'pb', 700, 300, 'Gi0/2', 'ok'],
  [8, 'Estación de trabajo', 'computadora', 'pb', 620, 450, 'Gi0/3', 'ok'],
  [9, 'Laptop', 'laptop', 'p1', 100, 150, 'AP Norte', 'ok'],
  [10, 'Impresora de tinta', 'impresora', 'pb', 100, 300, 'AP Norte', 'ok'],
  [11, 'Impresora 3D', 'impresora3d', 'pb', 400, 300, 'AP Norte', 'ok'],
  [12, 'Televisión', 'tv', 'pb', 300, 560, 'Gi0/6', 'ok'],
  [13, 'Consola', 'consola', 'pb', 420, 560, 'Gi0/7', 'ok'],
  [14, 'Cámara Entrada', 'camara', 'pb', 250, 980, 'AP Centro', 'ok'],
  [15, 'Cámara Garage', 'camara', 'pb', 750, 980, 'AP Centro', 'ok'],
  [16, 'Cámara Azotea', 'camara', 'p1', 780, 820, 'AP Azotea', 'aviso'],
  [17, 'Grabador de video', 'dvr', 'p1', 600, 500, 'Gi0/5', 'ok'],
  [18, 'Bocina Cocina', 'bocina', 'pb', 650, 800, 'AP Norte', 'ok'],
  [19, 'Bocina Recámara', 'bocina', 'p1', 300, 700, 'AP Sur', 'ok'],
  [20, 'Lavadora', 'lavadora', 'pb', 700, 500, 'AP Azotea', 'desconocido'],
  [21, 'Router del estudio', 'router', 'pb', 550, 420, 'Gi0/4', 'ok'],
  [22, 'Teléfono A', 'telefono', 'p1', 100, 500, 'AP Sur', 'ok'],
  [23, 'Teléfono B', 'telefono', 'pb', 400, 700, 'AP Centro', 'ok'],
  [24, 'iPad', 'tableta', 'pb', 300, 650, 'AP Centro', 'ok'],
  [25, 'Sensor de cisterna', 'iot', 'pb', 60, 940, 'AP Centro', 'caido'],
  [26, 'Disco de red', 'servidor', 'pb', 750, 400, 'Gi0/8', 'ok'],
];
const MODELO = { ap: 'EJ-AP1800', switch: 'EJ-3560', camara: 'EJ-CAM2', servidor: 'EJ-PI4', modem: 'EJ-ONT' };
const FAB = ['Fabricante Ejemplo', 'Norte Electrónica', 'Luz y Señal', 'Obsidiana Labs'];
const GARANTIA = { 2: 24, 4: 0, 8: 400, 10: -90, 14: 61 }, dia = (d) => new Date(AHORA + d * 864e5).toISOString().slice(0, 10);
export const equipos = LISTA.map(([n, nombre, tipo, piso, x, y, donde, estado]) => ({
  id: uid(n), nombre, tipo, icono: tipo, fabricante: FAB[n % 4], modelo: MODELO[tipo] ?? `EJ-${100 + n}`, dueno: n % 5 ? 'Casa' : 'Estudio', etapa: 'en_uso', notas: '',
  estado, estadoDesde: hace(estado === 'ok' ? 60 * 24 * (3 + (n % 9)) : estado === 'caido' ? 47 : 12),
  interfaces: [{ id: uid(100 + n), mac: mac(n), macPrivada: tipo === 'telefono', fabricante: FAB[n % 4], ip: `192.0.2.${n === 1 ? 1 : 10 + n}`, modoIp: n < 9 ? 'fija' : n % 2 ? 'reserva' : 'dhcp', ipEsperada: n === 16 ? '192.0.2.40' : n < 9 ? `192.0.2.${n === 1 ? 1 : 10 + n}` : null, vista: hace(estado === 'caido' ? 47 : 1), donde }],
  lugar: { piso, x, y, angulo: tipo === 'camara' ? 135 : null, etiqueta: null },
  vigilancia: { tipo: 'ping', puerto: null, calidad: tipo === 'ap', seApagaAProposito: ['lavadora', 'impresora3d', 'tv'].includes(tipo) },
  rolRed: { emisorSyslog: ['switch', 'ap'].includes(tipo), presencia: tipo === 'telefono' || tipo === 'tableta', puntoFijo: tipo === 'camara', ap: tipo === 'ap' ? nombre : null, regla: { switch: 'switch', computadora: 'computadora', impresora: 'impresora', camara: 'camaras' }[tipo] ?? null },
  flujos: tipo === 'camara' ? [{ tipo: 'tapo', canal: null, secreto: n === 16 ? 'falta' : 'puesto' }] : tipo === 'dvr' ? [1, 2, 3, 4].map((c) => ({ tipo: 'dahua', canal: c, secreto: 'puesto' })) : [],
  reemplazaA: null, revision: 3,
  serie: n % 3 ? '' : `EJ-SERIE-${n}`, softwareSO: n === 8 ? 'Sistema de ejemplo' : '', softwareVersion: n === 8 ? '11.2' : n === 2 ? '15.2(7)E6' : '', compra: n % 4 ? '' : '2024-03-15', garantia: GARANTIA[n] === undefined ? '' : dia(GARANTIA[n]), garantiaDias: GARANTIA[n] ?? null,
  etiquetas: tipo === 'camara' ? ['Vigilancia', ...(n === 14 ? ['entrada'] : [])] : n === 17 ? ['vigilancia'] : n === 24 ? ['Sala', 'préstamo'] : [],
  documentos: n === 2 ? [{ titulo: 'Manual', tipo: 'enlace', valor: 'https://example.com/manual.pdf' }, { titulo: 'Dónde está la factura', tipo: 'nota', valor: 'En la carpeta azul.\nSegundo cajón.' }] : [],
  softwareLeido: n === 2 ? { so: 'IOS', version: '15.2(7)E7', serie: 'EJ-SERIE-LEIDA', modelo: 'EJ-3560', fuente: 'snmp', primera: hace(60 * 24 * 9), ultima: hace(125) } : tipo === 'ap' ? { so: null, version: '17.15.6', serie: null, modelo: 'EJ-AP1800', fuente: 'restconf', primera: hace(60 * 24 * 30), ultima: hace(200) } : null,
}));
equipos.push({ ...structuredClone(equipos[13]), id: uid(27), nombre: 'Cámara anterior', etapa: 'retirado', estado: 'desconocido', interfaces: [{ ...equipos[13].interfaces[0], id: uid(127), mac: mac(27), ip: null, vista: hace(60 * 24 * 40) }], flujos: [] });
equipos.push({ ...structuredClone(equipos[24]), id: uid(28), nombre: 'Foco del pasillo', tipo: 'iot', icono: 'iot', etapa: 'aprobado', estado: 'ok', lugar: null, interfaces: [{ ...equipos[24].interfaces[0], id: uid(128), mac: mac(28), ip: '192.0.2.77', vista: hace(2), donde: 'AP Sur' }] });

const porNombre = Object.fromEntries(equipos.map((e) => [e.nombre, e]));
const aps = ['AP Norte', 'AP Centro', 'AP Sur', 'AP Azotea'];
let en = 200;
export const enlaces = equipos.filter((e) => e.etapa === 'en_uso' && e.nombre !== 'Switch').map((e) => {
  const d = e.interfaces[0].donde, wifi = aps.includes(d);
  return { id: uid(en++), a: { equipo: e.id, puerto: null }, b: wifi ? { equipo: porNombre[d].id, puerto: null } : { equipo: uid(2), puerto: d }, tipo: wifi ? 'wifi' : 'cable', origen: e.tipo === 'ap' || e.tipo === 'modem' ? 'manual' : 'descubierto', mbps: wifi ? [144, 433, 866][e.nombre.length % 3] : 1000 };
});
const POS = { Módem: [520, 0], Switch: [520, 170], 'AP Norte': [0, 360], 'AP Centro': [470, 360], 'AP Sur': [940, 360], 'AP Azotea': [1410, 360], 'Servidor Tonatiuh': [820, 90], 'Estación de trabajo': [820, 170], 'Disco de red': [820, 10], Televisión: [220, 90], Consola: [220, 170], 'Grabador de video': [220, 10], 'Router del estudio': [1080, 170] };
const hijos = {};
export const diagrama = {
  id: 'principal', titulo: 'Red de la casa',
  nodos: equipos.filter((e) => e.etapa === 'en_uso' && e.tipo !== 'telefono' && e.tipo !== 'tableta').map((e) => { // 1.20: los teléfonos y la tableta van en «Dispositivos comunes»
    if (POS[e.nombre]) return { equipo: e.id, x: POS[e.nombre][0], y: POS[e.nombre][1], grupo: null };
    const d = e.interfaces[0].donde, k = (hijos[d] = (hijos[d] ?? -1) + 1), b = POS[d] ?? [0, 0];
    return { equipo: e.id, x: b[0] - 80 + (k % 2) * 225, y: b[1] + 140 + Math.floor(k / 2) * 80, grupo: null };
  }),
  grupos: [{ id: uid(60), titulo: 'Núcleo', color: '#B88A2B', x: 180, y: -50, ancho: 880, alto: 310 }],
  enlaces: [], revision: 7,
};
for (const n of diagrama.nodos) if (n.y < 250 && n.x < 1000 && n.x > 180) n.grupo = uid(60);

const PUERTOS = { 'Gi0/1': 'Módem', 'Gi0/2': 'Servidor', 'Gi0/3': 'Estación de trabajo', 'Gi0/4': 'Router del estudio', 'Gi0/5': 'Grabador', 'Gi0/6': 'Televisión', 'Gi0/7': 'Consola', 'Gi0/8': 'Disco de red', 'Gi0/9': 'AP Norte', 'Gi0/10': 'AP Centro', 'Gi0/11': 'AP Sur', 'Gi0/12': 'AP Azotea', 'Gi0/13': '', 'Gi0/14': '', 'Gi0/15': '', 'Gi0/16': 'Reserva' };
const BPS = [38e6, 4e6, 12e6, 0.4e6, 9e6, 22e6, 0.1e6, 3e6, 6e6, 18e6, 8e6, 2e6];
export const puertos = Object.entries(PUERTOS).map(([puerto, descripcion], i) => {
  const n = i + 1, arriba = n <= 12, eq = equipos.find((e) => e.interfaces[0].donde === puerto);
  return {
    puerto, descripcion, estado: arriba ? 'arriba' : n === 16 ? 'apagado' : 'abajo', mbps: n === 7 ? 100 : arriba ? 1000 : 0, duplex: 'full', vlan: 1, troncal: n === 4,
    entradaBps: arriba ? BPS[i] : 0, salidaBps: arriba ? BPS[(i + 3) % 12] : 0, errores: n === 7 ? 14 : 0, descartes: n === 10 ? 231 : 0,
    poe: n >= 9 && n <= 12 ? { estado: 'entregando', clase: 4, watts: [9.5, 11.2, 9.8, 8.1][n - 9] } : n <= 8 ? { estado: 'buscando', clase: 0, watts: 0 } : null,
    vecino: n >= 9 && n <= 12 ? { nombre: descripcion, puerto: 'Gi0', plataforma: 'EJ-AP1800' } : null,
    macs: eq ? [{ mac: eq.interfaces[0].mac, equipo: eq.id, ip: eq.interfaces[0].ip }] : [], cambioHaceS: n === 7 ? 5400 : 86400 * (n + 2),
    protegido: n === 1 ? { bloquea: [], aviso: 'Es el módem: apagarlo deja a la casa sin internet.' } : n === 3 ? { bloquea: ['apagar', 'bounce', 'vlan'], aviso: 'Puerto protegido: desde aquí se administra la red.' } : null,
    lento: n === 7,
  };
});
/** Otro switch (contrato 1.12), con nombres de puerto que no son Gi…: solo con `switches` en /__sim. Po1 es el enlace con el principal. */
const libre = (puerto, descripcion, i, extra = {}) => ({ puerto, descripcion, estado: 'arriba', mbps: 100, duplex: 'full', vlan: 1, troncal: false, entradaBps: [2e6, 0.5e6, 7e6, 30e6][i], salidaBps: [1e6, 0.2e6, 3e6, 25e6][i], errores: 0, descartes: 0, poe: null, vecino: null, macs: [], cambioHaceS: 86400 * (i + 1), protegido: null, lento: false, ...extra });
export const puertosSotano = [libre('Fa0/1', 'Lavadora', 0), libre('Fa0/2', 'Bomba', 1), libre('Te1/1/1', 'Respaldo', 2), libre('Po1', 'Enlace al switch', 3, { troncal: true, vlan: null, mbps: 1000, vecino: { nombre: 'Switch', puerto: 'Gi0/2', plataforma: 'cisco WS-C3560' }, protegido: { bloquea: ['apagar', 'bounce', 'vlan', 'descripcion'], aviso: 'Enlace con Switch' } })];
export const sw = () => ({ temperatura: 48, cpu: 11, poeUsadoW: 38.6, poePresupuestoW: 240, encendidoS: 20304000, stpCambios: 3, sinGuardar: false, vlans: [1, 20], puertos, leido: hace(0), error: null });

// 1.17: RSSI ≥ −67 buena, hasta −75 regular; SNR ≥ 25 buena, desde 15 regular. Gana la peor.
const nivel = (v, b, r) => (v == null ? null : v >= b ? 'buena' : v >= r ? 'regular' : 'mala');
export const calidadDe = (rssi, snr) => ['mala', 'regular', 'buena'].find((x) => x === nivel(rssi, -67, -75) || x === nivel(snr, 25, 15)) ?? null;
const wifiDe = (e, i) => ({ mac: e.interfaces[0].mac, equipo: e.id, nombre: e.nombre, ip: e.interfaces[0].ip, ap: e.interfaces[0].donde, ssid: 'RedEjemplo', banda: i % 3 ? '5 GHz' : '2.4 GHz', canal: i % 3 ? [36, 44, 149][i % 3] : [1, 6, 11][i % 3], rssi: -44 - ((i * 7) % 34), snr: 46 - ((i * 5) % 28), mbps: i % 3 ? 866 : 144, desde: hace(30 + i * 41), calidad: calidadDe(-44 - ((i * 7) % 34), 46 - ((i * 5) % 28)), bloqueable: true });
export const clientes = equipos.filter((e) => e.etapa === 'en_uso' && aps.includes(e.interfaces[0].donde) && e.tipo !== 'ap' && e.estado !== 'caido').map(wifiDe);
clientes.push({ ...clientes[0], mac: mac(90), equipo: null, nombre: null, ip: '192.0.2.88', ap: 'AP Sur', ssid: null, banda: null, canal: null, rssi: null, snr: null, mbps: null, calidad: null, desde: hace(6) }); // recién llegado: aún no se le mide nada
export const listaAps = aps.map((nombre, i) => ({
  nombre, equipo: porNombre[nombre].id, modelo: 'EJ-AP1800', ip: porNombre[nombre].interfaces[0].ip, clientes: clientes.filter((c) => c.ap === nombre).length, senalPromedio: [-52, -56, -61, -67][i], calidad: ['buena', 'buena', 'regular', 'regular'][i],
  radios: [{ banda: '2.4 GHz', canal: [1, 6, 11, 1][i], anchoMhz: 20, encendido: i !== 3, usoCanal: [34, 41, 28, 0][i], estaciones: [2, 3, 1, 0][i], motivoApagado: i === 3 ? 'Apagado a mano' : null }, { banda: '5 GHz', canal: [36, 44, 149, 157][i], anchoMhz: 80, encendido: true, usoCanal: [12, 18, 9, 6][i], estaciones: [4, 5, 3, 2][i], motivoApagado: null }],
}));
export const internet = { enLinea: true, modem: true, latenciaMs: 12, perdidaPct: 0, bajadaMbps: 96, subidaMbps: 98, velocidadMedida: hace(74), consumoBajadaBps: 38e6, consumoSubidaBps: 4.1e6, caidas7d: 2, caidas30d: 4, caidoMin7d: 26.5, ultimaCaida: { inicio: hace(60 * 31), minutos: 24 } };
export const incidentes = [
  { id: hace(60 * 31), inicio: hace(60 * 31), fin: hace(60 * 31 - 24), causa: 'internet', titulo: 'Se cayó internet', porque: 'El módem contestó todo el tiempo y la casa siguió: fue del proveedor.', linea: [{ cuando: hace(60 * 31), texto: 'Dejó de contestar internet', fuente: 'internet' }, { cuando: hace(60 * 31 - 3), texto: 'El módem sigue contestando en 1 ms', fuente: 'internet' }, { cuando: hace(60 * 31 - 24), texto: 'Volvió internet', fuente: 'internet' }] },
  { id: hace(60 * 66), inicio: hace(60 * 66), fin: hace(60 * 66 - 2), causa: 'puerto', titulo: 'Se cayó solo el puerto Gi0/7', porque: 'El resto del switch siguió con enlace.', linea: [{ cuando: hace(60 * 66), texto: 'Gi0/7 abajo', fuente: 'switch' }, { cuando: hace(60 * 66 - 2), texto: 'Gi0/7 arriba a 100 Mb/s', fuente: 'switch' }] },
  { id: hace(60 * 130), inicio: hace(60 * 130), fin: hace(60 * 130 - 41), causa: 'luz', titulo: 'Se fue la luz', porque: 'Cayeron a la vez el switch, los AP y el módem.', linea: [{ cuando: hace(60 * 130), texto: 'Nada contesta', fuente: 'internet' }, { cuando: hace(60 * 130 - 41), texto: 'Arrancó el switch', fuente: 'syslog' }] },
];
export const presencia = ['Teléfono A', 'Teléfono B', 'iPad'].map((n, i) => ({ equipo: porNombre[n].id, nombre: n, enCasa: i !== 1, piso: i === 1 ? null : porNombre[n].lugar.piso, donde: i === 1 ? 'Fuera' : porNombre[n].interfaces[0].donde, vista: hace(i === 1 ? 192 : i === 2 ? 1700 : 1) })).map((x) => (x.nombre === 'iPad' ? { ...x, enCasa: false, piso: null, donde: 'Fuera' } : x));
export const resumen = () => ({
  estado: 'aviso', internet, problemas: equipos.filter((e) => e.etapa === 'en_uso' && ['caido', 'aviso'].includes(e.estado)).length, porRevisar: salud.filter((h) => h.nivel !== 'info').length, desconocidosHoy: 1, clientes: clientes.length, presencia, equipos: equipos.filter((e) => e.etapa !== 'retirado').map((e) => ({ id: e.id, estado: e.estado })),
  trafico: enlaces.map((l) => { const p = puertos.find((x) => x.puerto === l.b.puerto); return { enlace: l.id, entradaBps: p ? p.entradaBps : entre(1e4, 6e6), salidaBps: p ? p.salidaBps : entre(1e4, 2e6) }; }),
  ultimaCaida: incidentes[0],
});
export const serie = (clave, unidad, horas, base, amp, sobre) => {
  const n = Math.min(144, horas * 6), paso = (horas * 60) / n;
  return { clave, unidad, porHora: horas > 48, puntos: Array.from({ length: n + 1 }, (_, i) => {
    const t = AHORA - (n - i) * paso * 60000, h = new Date(t).getUTCHours() + i / 60;
    let v = base + amp * (Math.sin((h / 24) * 2 * Math.PI) + 0.5 * Math.sin(i / 3.1) + (azar() - 0.5) * 0.8);
    if (sobre && i % 47 === 30) v += amp * sobre;
    v = Math.round(v * 10) / 10;
    if (base > 0) v = Math.max(0, v);
    return { t: new Date(t).toISOString(), v: i > n * 0.62 && i < n * 0.65 ? null : v, min: base < 0 ? v - 4 : Math.round(v * 8) / 10, max: base < 0 ? v + 4 : Math.round(v * 12) / 10 };
  }) };
};

const base = ['!', 'version 15.2', 'service timestamps log datetime msec localtime', 'no service password-encryption', '!', 'hostname SW-EJEMPLO', '!', 'logging buffered 16384', 'no logging console', 'enable secret ‹oculto 3fa1›', '!', 'clock timezone CST -6 0', 'system mtu routing 1500', 'ip routing', 'ip domain-name ejemplo.lan', '!', 'spanning-tree mode rapid-pvst', 'spanning-tree extend system-id', '!', 'vlan internal allocation policy ascending', '!'];
for (const [p, n] of Object.entries(PUERTOS)) base.push(`interface GigabitEthernet${p.slice(2)}`, ...(n ? [` description ${n.normalize('NFD').replace(/[^\x20-\x7e]/g, '')}`] : []), ' switchport access vlan 1', ' switchport mode access', ...(p === 'Gi0/16' ? [' shutdown'] : []), ' spanning-tree portfast', '!');
base.push('interface Vlan1', ' ip address 192.0.2.12 255.255.255.0', ' no ip route-cache', '!', 'ip default-gateway 192.0.2.1', 'ip http server', 'ip http secure-server', '!', 'logging trap informational', 'logging host 192.0.2.17', 'snmp-server view LIMITADA iso excluded', 'snmp-server view LIMITADA 1.3.6.1.2.1.31 included', 'snmp-server group LECTURA v3 priv read LIMITADA', '!', 'line con 0', ' logging synchronous', 'line vty 0 4', ' login local', ' transport input ssh', 'line vty 5 15', ' login local', ' transport input ssh', '!', 'ntp server 192.0.2.1', 'end');
export const CONFIGS = {
  '20261129-120003': base,
  '20261122-120004': base.map((l) => (l === ' description Televisin' ? ' description TV vieja' : l === 'no logging console' ? 'logging console' : l)).filter((l) => l !== 'ip routing'),
  '20261115-120002': base.map((l) => (l === 'hostname SW-EJEMPLO' ? 'hostname SWITCH' : l)).filter((l) => !l.includes('snmp-server view')),
};
CONFIGS.ahora = [...base]; CONFIGS.ahora[CONFIGS.ahora.indexOf('logging trap informational')] = 'logging trap warnings'; CONFIGS.ahora.splice(CONFIGS.ahora.indexOf('ntp server 192.0.2.1'), 0, 'ntp source Vlan1');
CONFIGS.arranque = base;

export const respaldos = [
  { equipo: 'switch', nombre: 'Switch', automatico: true, arranque: true, respaldos: ['20261129-120003', '20261122-120004', '20261115-120002'].map((id, i) => ({ id, tipo: 'texto', bytes: 6404 - i * 61, tomado: hace(i * 10080 + 6), origen: i ? 'semanal' : 'boton' })) },
  { equipo: 'wifi', nombre: 'Controlador Wi-Fi', automatico: true, arranque: false, respaldos: [{ id: '20261129-120101', tipo: 'texto', bytes: 24120, tomado: hace(8), origen: 'semanal' }] },
  { equipo: 'router', nombre: 'Router del estudio', automatico: false, arranque: false, respaldos: [{ id: '20261018-090000', tipo: 'binario', bytes: 9216, tomado: hace(60 * 24 * 42), origen: 'subido' }] },
];

const acto = (n, min, quien, que, objeto, antes, despues, ok = true, detalle = '') => ({ n, cuando: hace(min), quien, desde: '192.0.2.60', que, objeto, antes, despues, ok, detalle, hash: (n * 2654435761 % 2 ** 32).toString(16).padStart(8, '0').repeat(8) });
export const bitacora = [
  acto(412, 4, 'admin', 'sesion.entrar', null, null, null), acto(411, 20, 'admin', 'equipo.editar', 'Cámara Azotea', 'IP 192.0.2.26', 'IP 192.0.2.40'), acto(410, 96, 'lector', 'sesion.entrar', null, null, null),
  acto(409, 130, 'admin', 'accion.bounce', 'Gi0/7', 'arriba', 'arriba', true, 'Enlace de vuelta en 6 s'), acto(408, 133, 'admin', 'accion.bounce', 'Gi0/3', 'arriba', null, false, 'Puerto protegido'), acto(407, 1441, 'admin', 'respaldo.descargar', 'Switch 20261122', null, null), acto(406, 1500, 'pared', 'sesion.entrar', 'Pantalla de la sala', null, null), acto(405, 2900, 'admin', 'sesion.fallo', null, null, null, false, 'Contraseña incorrecta'),
];
export const dias = Array.from({ length: 30 }, (_, i) => { const sin = [4, 0, 0, 0, 24, 0, 1, 0, 0, 41][i % 10]; const tel = sin > 20 ? sin - 3 : sin; return { periodo: new Intl.DateTimeFormat('en-CA', { timeZone: 'UTC' }).format(AHORA - i * 864e5), minutos: 1440, sinInternet: sin, porProveedor: tel, enCasa: sin - tel, disponibilidad: Math.round((1 - sin / 1440) * 10000) / 100, latenciaMs: 11 + (i % 4), bajadaMbps: 96 - (i % 5) * 3, subidaMbps: 98 - (i % 3) }; });
export const meses = ['2026-11', '2026-10', '2026-09'].map((periodo, i) => ({ periodo, minutos: 43200, sinInternet: [126, 88, 301][i], porProveedor: [101, 80, 260][i], enCasa: [25, 8, 41][i], disponibilidad: [99.71, 99.8, 99.3][i], latenciaMs: 12, bajadaMbps: 94, subidaMbps: 97 }));
export const direcciones = Array.from({ length: 254 }, (_, k) => {
  const ip = `192.0.2.${k + 1}`, e = equipos.find((x) => x.interfaces[0].ip === ip);
  return { ip, equipo: e?.id ?? null, nombre: e?.nombre ?? null, mac: e?.interfaces[0].mac ?? null, modo: e ? e.interfaces[0].modoIp : 'libre', vista: e ? e.interfaces[0].vista : null, diferencia: e && e.interfaces[0].ipEsperada && e.interfaces[0].ipEsperada !== ip ? `Se esperaba ${e.interfaces[0].ipEsperada}` : null };
});
Object.assign(direcciones[60], { modo: 'dhcp', mac: mac(90), vista: hace(6) }); // con MAC y sin equipo: no está libre
export const camaras = [
  ...equipos.filter((e) => e.tipo === 'camara' && e.etapa === 'en_uso').map((e, i) => ({ id: `cam-${i + 1}-x7`, equipo: e.id, canal: 1, nombre: e.nombre, lugar: e.lugar, estado: e.estado, codec: 'h264', ultimaImagen: hace(e.estado === 'ok' ? 0 : 12) })),
  ...['Patio', 'Pasillo', 'Calle', 'Escalera'].map((n, i) => ({ id: `dvr-${i + 1}-k2`, equipo: uid(17), canal: i + 1, nombre: n, lugar: { piso: 'pb', x: 100 + i * 150, y: 120, angulo: 90, etiqueta: null }, estado: 'ok', codec: i % 2 ? 'h265' : 'h264', ultimaImagen: hace(0) })),
];
export const porAprobar = [
  { mac: mac(90), macPrivada: true, fabricante: '', ip: '192.0.2.88', donde: 'AP Sur', primera: hace(6), ultima: hace(0) },
  { mac: mac(91), macPrivada: false, fabricante: 'Luz y Señal', ip: '192.0.2.89', donde: 'AP Centro', primera: hace(1900), ultima: hace(3) },
];
export const eventosRed = [
  ['conecta', 'Teléfono A', null, 'AP Sur', 3], ['roaming', 'Teléfono A', 'AP Centro', 'AP Sur', 3], ['mac_nueva', mac(90), null, 'AP Sur', 6], ['desconecta', 'Teléfono B', 'AP Centro', null, 192], ['velocidad', 'Gi0/7', '1000', '100', 90], ['puerto', 'Gi0/7', 'abajo', 'arriba', 92], ['puerto', 'Gi0/7', 'arriba', 'abajo', 94], ['roaming', 'iPad', 'AP Norte', 'AP Centro', 141], ['poe', 'Gi0/12', '7.2 W', '8.1 W', 260],
].map(([tipo, quien, de, a, m]) => { const x = porNombre[quien]; return { cuando: hace(m), tipo, objeto: x ? x.interfaces[0].mac : quien, equipo: x?.id ?? null, nombre: x?.nombre ?? PUERTOS[quien] ?? null, de, a }; }); // objeto: la MAC o el puerto, como el núcleo
for (let i = 0; i < 70; i++) { const x = porNombre[['Teléfono A', 'iPad', 'Laptop'][i % 3]]; eventosRed.push({ cuando: hace(300 + i * 37), tipo: 'roaming', objeto: x.interfaces[0].mac, equipo: x.id, nombre: x.nombre, de: aps[i % 4], a: aps[(i + 1) % 4] }); }
export const salud = [
  // 1.16: los topes del núcleo (series.MaxMACs = 2048, syslogred.PorMinutoConfig = 60), con sus textos
  { nivel: 'revisar', regla: 'macs_tope', objeto: 'Switch', equipo: null, que: 'Se llegó al tope de 2048 MACs seguidas: entran las nuevas y salen las vistas hace más tiempo', revisar: 'Una inundación de MACs en un puerto de orilla, o un equipo que cambia de MAC sin parar', textos: { que: { clave: 'hallazgo.macs_tope.que', datos: { n: 2048 } }, revisar: { clave: 'hallazgo.macs_tope.revisar', datos: {} } } },
  { nivel: 'revisar', regla: 'config_topado', objeto: 'Syslog', equipo: null, que: 'Llegaron más de 60 «CONFIG_I» por minuto de un emisor: se descartaron los de más', revisar: 'Alguien en la red manda mensajes con la IP del switch o del EWC; los cambios de ese minuto pueden faltar en la línea de tiempo', textos: { que: { clave: 'hallazgo.config_topado.que', datos: { n: 60 } }, revisar: { clave: 'hallazgo.config_topado.revisar', datos: {} } } },
  { nivel: 'problema', regla: 'caido', objeto: mac(25), equipo: uid(25), nombre: 'Sensor de cisterna', que: 'No contesta desde hace 47 minutos', revisar: 'Su corriente; es el más lejano del AP Centro' },
  { nivel: 'revisar', regla: 'puerto_lento', objeto: 'Gi0/7', equipo: uid(13), puerto: 'Gi0/7', nombre: 'Consola', que: 'Enlazó a 100 Mb/s y suma 14 errores', revisar: 'El cable de la consola' },
  { nivel: 'revisar', regla: 'ip_distinta', objeto: mac(16), equipo: uid(16), nombre: 'Cámara Azotea', que: 'Contesta en 192.0.2.26 y se esperaba 192.0.2.40', revisar: 'La reserva en el módem' },
  { nivel: 'revisar', regla: 'descartes', objeto: 'Gi0/10', equipo: uid(4), puerto: 'Gi0/10', nombre: 'AP Centro', que: '231 descartes de salida en 24 horas', revisar: 'Si coincide con mucho video' },
  { nivel: 'info', regla: 'radio_apagado', objeto: 'Azotea · 2.4 GHz', nombre: null, equipo: uid(6), que: 'Radio de 2.4 GHz apagado a mano', revisar: 'Nada, si fue a propósito' },
];
export const vecinos = { leido: hace(22), vecinos: ['Casa vecina', 'RedInvitada', 'OtraRed', 'Local 4', 'Red del parque'].map((ssid, i) => ({ mac: mac(120 + i), ssid, rssi: -58 - i * 6, ap: aps[i % 4], banda: i % 2 ? '5 GHz' : '2.4 GHz', canal: [6, 36, 1, 149, 11][i], propio: null })), canales: [1, 6, 11, 36, 44, 149].map((canal, i) => ({ banda: i < 3 ? '2.4 GHz' : '5 GHz', canal, redes: [4, 10, 3, 2, 1, 3][i], masFuerte: [-61, -50, -66, -70, -80, -64][i] })), sugerencias: [{ ap: 'AP Centro', canal: 6, sugerido: 11, carga: { 1: 64, 6: 120, 11: 38 } }, { ap: 'AP Norte', canal: 1, sugerido: null, carga: { 1: 30, 6: 96, 11: 44 } }] };
const anillo = (c) => { const ap = porNombre[c.ap].lugar, e = equipos.find((x) => x.id === c.equipo); const real = e?.lugar && e.lugar.piso === ap.piso ? Math.round(Math.hypot(e.lugar.x - ap.x, e.lugar.y - ap.y)) : null; const dd = Math.max(60, Math.round(real ? real * (0.85 + azar() * 0.3) : 180 + azar() * 220)); return { mac: c.mac, equipo: c.equipo, ap: c.ap, dCm: dd, dMinCm: Math.round(dd * 0.75), dMaxCm: Math.round(dd * 1.3), realCm: real }; };
export const anillos = clientes.filter((c) => c.rssi !== null).map(anillo); // sin señal no hay distancia
export const mapa = { aps: aps.map((a, i) => ({ ap: a, lugar: porNombre[a].lugar, p0: -40 + i, n: 3, fuente: ['propia', 'propia', 'casa', 'tipica'][i] })), anillos };
export const revisiones = [
  { id: uid(301), cuando: hace(20), quien: 'admin', objeto: 'equipo', objetoId: uid(16), resumen: 'Cambió la IP esperada', antes: { ipEsperada: '192.0.2.26' }, despues: { ipEsperada: '192.0.2.40' }, deshecha: false },
  { id: uid(302), cuando: hace(4000), quien: 'admin', objeto: 'equipo', objetoId: uid(16), resumen: 'Cambió el nombre', antes: { nombre: 'Cámara nueva' }, despues: { nombre: 'Cámara Azotea' }, deshecha: false },
];

// Ola 2: auditoría y línea de tiempo, sintéticas.
const hallazgo = (id, gravedad, que, porque, x = {}) => ({ id, regla: id.split('.')[0], gravedad, que, porque, objeto: x.puerto ?? x.bloque ?? 'todo el equipo', puerto: null, bloque: null, lineas: [], falta: false, comando: [], revisar: null, plantilla: null, silenciado: null, textos: { que: { clave: `auditoria.${id.split('.')[0].toLowerCase()}.titulo`, datos: {} }, porque: { clave: `auditoria.${id.split('.')[0].toLowerCase()}.porque`, datos: {} } }, ...x });
export const auditoria = () => [{
  equipo: 'switch', nombre: 'Switch 3560-CX', respaldo: '20261129-120003', tomado: hace(60 * 24 * 4), calificacion: 71, motivo: null, revisadas: 22, total: 24, cumplen: 17, textos: { nombre: { clave: 'respaldo.equipo.switch', datos: {} } },
  hallazgos: [
    hallazgo('S3', 'alta', 'Escritura SNMP sin lista de acceso', 'Cualquiera en la red puede probar esa credencial.', { bloque: 'snmp-server', objeto: 'snmp-server', lineas: [{ n: 118, texto: 'snmp-server group LECTURA v3 priv read LIMITADA' }], revisar: 'Decide qué equipos pueden preguntar y ponles una lista.' }),
    hallazgo('S8.usuario', 'alta', 'Contraseña en claro o reversible', 'Con la configuración en la mano se lee la contraseña.', { objeto: 'enable', lineas: [{ n: 10, texto: 'enable secret ‹oculto 3fa1›' }], comando: ['configure terminal', 'no enable password', 'end'] }),
    hallazgo('S11.line_con_0', 'media', 'Una sesión que nunca se cierra sola', 'Con exec-timeout 0 0, una consola abierta se queda abierta.', { bloque: 'line con 0', objeto: 'line con 0', lineas: [{ n: 131, texto: ' logging synchronous' }], comando: ['line con 0', 'exec-timeout 10 0'] }),
    hallazgo('S18.Gi0-9', 'media', 'Portfast sin protección contra lazos', 'Si alguien conecta un switch en ese puerto, no se bloquea.', { puerto: 'Gi0/9', objeto: 'Gi0/9', bloque: 'interface GigabitEthernet0/9', falta: true, plantilla: 'pc' }),
    hallazgo('S20.Gi0-13', 'baja', 'Puerto en uso sin descripción, o que no dice quién está', 'Al fallar cuesta saber qué hay del otro lado.', { puerto: 'Gi0/13', objeto: 'Gi0/13', falta: true, silenciado: { motivo: 'es de visitas', quien: 'admin', cuando: hace(60 * 50) } }),
    hallazgo('S23', 'informativa', 'Sin registro de comandos', 'De un cambio hecho por consola solo se sabe que hubo uno.', { falta: true }),
  ],
  noSeSabe: [{ regla: 'S15', que: 'Puerto que negocia si es troncal', motivo: 'IOS no escribe el valor de fábrica: no se sabe cuál es en este', textos: { que: { clave: 'auditoria.s15.titulo', datos: {} }, motivo: { clave: 'auditoria.motivo.fabrica', datos: {} } } }, { regla: 'S24', que: 'Lo que corre no es lo que está guardado', motivo: 'Hace falta también la configuración de arranque', textos: { que: { clave: 'auditoria.s24.titulo', datos: {} }, motivo: { clave: 'auditoria.motivo.dos_respaldos', datos: {} } } }],
}];
const cambio = (id, min, tipo, que, x = {}) => ({ id, cuando: hace(min), hasta: null, equipo: 'switch', carril: 'configuracion', tipo, que, quien: null, desde: null, puerto: null, origenes: [], candidatos: [], quedoIgual: false, bloques: [], corta: false, respaldoA: null, respaldoB: null, noSeSabe: [], enlazados: [], ...x, ...(x.origenes?.length && x.origenes.every((o) => o.tipo === 'syslog') ? { sinComprobar: true } : {}) }); // 1.16: solo el syslog lo dice
export const linea = () => [
  cambio('ver-1', 30, 'version', 'Se vio otra versión en Switch: 15.2(7)E6 → 15.2(7)E7', { carril: 'otros', equipo: 'switch', equipoId: uid(2), hasta: hace(20), origenes: [{ tipo: 'version', ref: uid(950), cuando: hace(20) }], noSeSabe: [{ campo: 'quien', motivo: 'Se leyó del equipo, y él no dice quién lo cambió', textos: { motivo: { clave: 'linea.motivo.version', datos: {} } } }] }),
  cambio('b-1', 35, 'accion', 'Bloqueó en el Wi-Fi: Tableta ejemplo', { equipo: 'ewc', quien: 'admin', origenes: [{ tipo: 'accion', ref: uid(960), cuando: hace(35) }], textos: { que: { clave: 'linea.bloqueo.bloquear', datos: { nombre: 'Tableta ejemplo' } } } }),
  cambio('a-1', 40, 'accion', 'Reiniciar enlace en Gi0/9', { quien: 'admin', desde: '192.0.2.60', puerto: 'Gi0/9', origenes: [{ tipo: 'accion', ref: uid(801), cuando: hace(40) }, { tipo: 'syslog', ref: 'SYS-5-CONFIG_I', cuando: hace(40) }], enlazados: [{ cuando: hace(39), tipo: 'efecto', puerto: 'Gi0/9', texto: 'Gi0/9: arriba → abajo' }], textos: { que: { clave: 'linea.accion', datos: { accion: 'bounce', puerto: 'Gi0/9' } } } }),
  cambio('e-1', 39, 'efecto', 'Gi0/9: arriba → abajo', { carril: 'otros', puerto: 'Gi0/9', origenes: [{ tipo: 'evento', ref: 'puerto', cuando: hace(39) }] }),
  cambio('p-1', 300, 'plan', 'Para PC en Gi0/13', { quien: 'operador', desde: '192.0.2.34', puerto: 'Gi0/13', origenes: [{ tipo: 'plan', ref: uid(802), cuando: hace(300) }], bloques: [{ bloque: 'interface GigabitEthernet0/13', filas: [{ t: 'cambia', a: ' description libre', b: ' description mesa', na: 61, nb: 61 }, { t: 'agrega', a: null, b: ' spanning-tree bpduguard enable', na: null, nb: 66 }] }], respaldoA: '20261122-120004', respaldoB: '20261129-120003', textos: { que: { clave: 'linea.plan', datos: { plantilla: { clave: 'plantilla.pc.nombre', datos: {} }, puerto: 'Gi0/13' } } } }),
  cambio('s-1', 1400, 'sesion', 'admin tocó la configuración', { quien: 'admin', desde: '192.0.2.60', quedoIgual: true, origenes: [{ tipo: 'syslog', ref: 'SYS-5-CONFIG_I', cuando: hace(1400) }], noSeSabe: [{ campo: 'bloques', motivo: 'No hubo un respaldo entre medio', textos: { motivo: { clave: 'linea.motivo.sin_respaldo', datos: {} } } }], textos: { que: { clave: 'linea.sesion', datos: { quien: 'admin' } } } }),
  cambio('i-1', 2000, 'inventario', 'Se renombró un equipo', { carril: 'otros', quien: 'admin', origenes: [{ tipo: 'revision', ref: '12', cuando: hace(2000) }] }),
  cambio('r-1', 60 * 24 * 11, 'renglones', 'Cambió Gi0/6; pudo ser uno de 2', { hasta: hace(60 * 24 * 4), puerto: 'Gi0/6', origenes: [{ tipo: 'respaldo', ref: '20261129-120003', cuando: hace(60 * 24 * 4) }], candidatos: [{ quien: 'admin', desde: '192.0.2.60', cuando: hace(60 * 24 * 6) }, { quien: null, desde: null, cuando: hace(60 * 24 * 5) }], bloques: [{ bloque: 'interface GigabitEthernet0/6', filas: [{ t: 'cambia', a: ' description TV vieja', b: ' description Televisin', na: 40, nb: 40 }, { t: 'quita', a: ' shutdown', b: null, na: 41, nb: null }] }], corta: true, respaldoA: '20261122-120004', respaldoB: '20261129-120003', noSeSabe: [{ campo: 'quien', motivo: 'Hubo varios en ese lapso', textos: { motivo: { clave: 'linea.motivo.varios', datos: {} } } }], textos: { que: { clave: 'linea.uno_de', datos: { que: 'Gi0/6', n: 2 } } } }),
  cambio('g-1', 60 * 24 * 12, 'guardado', 'Se guardó la configuración', { quien: 'admin', desde: '192.0.2.60', origenes: [{ tipo: 'accion', ref: uid(803), cuando: hace(60 * 24 * 12) }], textos: { que: { clave: 'linea.guardado', datos: {} } } }),
  ...Array.from({ length: 140 }, (_, k) => cambio(`v-${k}`, 60 * 24 * (14 + k), 'sesion', 'Alguien tocó la configuración', { equipo: k % 3 ? 'switch' : 'ewc', origenes: [{ tipo: 'syslog', ref: 'SYS-5-CONFIG_I', cuando: hace(60 * 24 * (14 + k)) }], noSeSabe: [{ campo: 'quien', motivo: 'El mensaje del switch no lo dice', textos: { motivo: { clave: 'linea.motivo.no_lo_dice', datos: {} } } }], textos: { que: { clave: 'linea.sesion_alguien', datos: {} } } })),
];

// Olas 4a y 5, sintéticas.
const prog = (n, x) => ({ id: uid(n), valor: null, zona: 'UTC', quien: 'admin', creada: hace(60 * 24 * 14), activa: true, siguiente: null, cancelada: null, ultima: null, motivoNo: null, ...x });
export const programadas = () => [
  prog(921, { accion: 'poe_apagar', puerto: 'Gi0/9', cuando: { tipo: 'semanal', hora: '23:30', dias: ['lunes', 'martes'] }, siguiente: hace(-60 * 30), ultima: { tocaba: hace(60 * 24 * 5), cuando: null, resultado: 'no_se_hizo', accion: null, motivo: 'A esa hora Tonatiuh no estaba corriendo', textos: { motivo: { clave: 'programada.no.apagado', datos: {} } } } }),
  prog(922, { accion: 'bounce', puerto: 'Gi0/6', cuando: { tipo: 'una', fecha: hace(-60 * 24 * 3).slice(0, 10), hora: '04:00' }, siguiente: hace(-60 * 24 * 3), motivoNo: 'Gi0/6 tiene un plan sin cerrar', textos: { motivoNo: { clave: 'programada.no.plan', datos: { puerto: 'Gi0/6' } } } }),
  prog(923, { accion: 'prender', puerto: 'Gi0/16', cuando: { tipo: 'una', fecha: hace(60 * 24 * 2).slice(0, 10), hora: '08:00' }, activa: false, ultima: { tocaba: hace(60 * 24 * 2), cuando: hace(60 * 24 * 2), resultado: 'hecha', accion: uid(811), motivo: 'Se hizo', textos: { motivo: { clave: 'programada.hecha', datos: {} } } } }),
  // 1.16: vino de una importación con aviso; espera que el dueño la confirme con PIN
  prog(925, { accion: 'poe_reiniciar', puerto: 'Gi0/9', cuando: { tipo: 'semanal', hora: '05:00', dias: ['miercoles'] }, activa: false, porConfirmar: true, aviso: 'Deja sin red a AP Norte y a sus clientes.', siguiente: null }),
  prog(924, { accion: 'apagar', puerto: 'Gi0/13', cuando: { tipo: 'semanal', hora: '01:00', dias: ['domingo'] }, activa: false, cancelada: { quien: 'admin', cuando: hace(300) } }),
];
const entera = (pct = 100, motivo = null, clave = null, datos = {}) => ({ desde: '2026-11-01T00:00:00Z', hasta: '2026-12-01T00:00:00Z', pct, motivo, ...(clave ? { textos: { motivo: { clave, datos } } } : {}) });
export const reportes = () => [{ mes: '2026-12', completo: false, desde: '2026-12-01T00:00:00Z' }, { mes: '2026-11', completo: true, desde: '2026-11-01T00:00:00Z' }];
export const reporte = (mes) => (reportes().some((r) => r.mes === mes) ? {
  mes, zona: 'UTC', desde: `${mes}-01T00:00:00Z`, hasta: mes === '2026-12' ? hace(0) : '2026-12-01T00:00:00Z', completo: mes !== '2026-12',
  dias: Array.from({ length: mes === '2026-12' ? 31 : 30 }, (_, i) => { const sin = i === 8 || i === 9; return { fecha: `${mes}-${String(i + 1).padStart(2, '0')}`, disponibilidad: sin ? null : 99 + (i % 5) / 5, sinInternet: sin ? null : (i * 7) % 23 === 0 ? 41 : i % 6 === 0 ? 4 : 0, bajadaGb: sin ? null : 9 + ((i * 13) % 17), subidaGb: sin ? null : 1.4, kwh: sin ? null : 0.9 }; }),
  internet: { disponibilidad: 99.71, minutos: 40320, sinInternet: 126, porProveedor: 101, enCasa: 25, latenciaMs: 12, bajadaMbps: 94, subidaMbps: 97, cobertura: entera(93, 'Hubo ratos sin medir', 'reporte.cobertura.huecos') },
  caidas: { total: 3, lista: [{ inicio: hace(60 * 24 * 9), minutos: 41, de: 'proveedor' }, { inicio: hace(60 * 24 * 12), minutos: 25, de: 'casa' }, { inicio: hace(60 * 24 * 20), minutos: 4, de: 'no_se_sabe' }], corta: false, cobertura: entera() },
  consumo: { bajadaGb: 410.5, subidaGb: 60.2, puertos: [{ puerto: 'Gi0/5', nombre: 'Grabador', gb: 120.4 }, { puerto: 'Gi0/9', nombre: 'AP Norte', gb: 88.1 }, { puerto: 'Gi0/13', nombre: null, gb: 3.2 }], cobertura: entera(), coberturaPuertos: entera(97, 'De eso solo se guardan 30 días', 'reporte.cobertura.podado', { n: 30 }) },
  energia: { kwh: 21.4, cobertura: entera() },
  cambios: { acciones: [{ accion: 'bounce', hechas: 2, fallidas: 0 }, { accion: 'poe_reiniciar', hechas: 1, fallidas: 1 }], planes: 1, programadas: { hechas: 8, fallidas: 0, noHechas: 1 }, lista: [{ cuando: hace(60 * 24 * 12), que: 'Se guardó la configuración', quien: 'admin', tipo: 'guardado', textos: { que: { clave: 'linea.guardado', datos: {} } } }, { cuando: hace(60 * 24 * 13), que: 'Alguien tocó la configuración', quien: null, tipo: 'sesion', textos: { que: { clave: 'linea.sesion_alguien', datos: {} } } }], corta: true, inventario: 4, configuracion: 3, cobertura: entera() },
  salud: { incidentes: [{ causa: 'internet', total: 2 }, { causa: 'algo_nuevo', total: 1 }], equipos: [{ equipo: uid(13), nombre: 'Cámara Azotea', caidas: 4, minutos: 210 }], cobertura: entera() },
  respaldos: [{ equipo: 'switch', nombre: 'Switch 3560-CX', total: 5, ultimo: hace(60 * 24 * 2) }],
} : null);
const medida = (d, h, valor, muestras, dias) => ({ desde: hace(60 * 24 * d), hasta: hace(60 * 24 * h), valor, muestras, dias });
const tend = (id, x) => ({ id, objeto: 'puerto', puerto: null, mac: null, equipo: null, nombre: null, regla: 'Los últimos 7 días contra los 21 de antes, por día', unidad: 'errores/día', veredicto: 'se_degrada', confianza: 'alta', desde: null, muestras: 40000, cambios: [], serie: null, motivo: '', puedeSer: [], revisar: null, ...x });
export const tendencias = () => ({ calculado: hace(20), datos: [
  tend('errores.Gi0-7', { puerto: 'Gi0/7', nombre: 'Consola', que: 'errores', antes: medida(28, 7, 0.2, 30000, 21), ahora: medida(7, 0, 45, 10000, 7), desde: hace(60 * 24 * 6), motivo: 'Pasó de 0.2 a 45 errores/día', puedeSer: ['Cambió el equipo conectado'], revisar: 'Revisar el cable y el conector, y probar otro puerto', serie: { clave: 'sw.cpu', horas: 168 } }),
  tend('velocidad.Gi0-6', { puerto: 'Gi0/6', nombre: 'Televisión', que: 'velocidad', unidad: 'Mb/s', veredicto: 'se_degrada', confianza: 'media', antes: medida(22, 7, 1000, 12, 15), ahora: medida(7, 0, 100, 4, 7), motivo: 'De 1000 a 100 Mb/s; 2 cambios', cambios: [{ cuando: hace(60 * 24 * 3), de: '1000', a: '100' }, { cuando: hace(60 * 24 * 8), de: null, a: '1000' }] }),
  tend('senal.00-00-5e-00-53-18', { objeto: 'cliente', mac: '00:00:5e:00:53:18', equipo: uid(24), nombre: 'iPad', que: 'senal', unidad: 'dBm', veredicto: 'estable', antes: medida(28, 7, -58, 900, 21), ahora: medida(7, 0, -57, 300, 7), motivo: 'Sigue parecido: -58 y -57 dBm' }),
], sinHistoria: [{ objeto: 'puerto', puerto: 'Gi0/9', mac: null, equipo: null, nombre: 'AP Norte', que: 'cable', dias: 1, faltan: 1, motivo: 'Hay 1 prueba de cable; hacen falta dos', textos: { motivo: { clave: 'tendencia.sin_pruebas', datos: { n: 1 } } } }] });

// 4b (1.9) y ficha (1.10), sintéticos.
export const bloqueados = () => [
  { mac: mac(94), nombre: 'Tableta ejemplo', equipo: null, macPrivada: true, tipo: 'a_mano', marca: 'Tonatiuh-0197a000', quien: 'admin', desde: hace(35), motivo: 'Se perdió', puede: true, motivoNo: null },
  { mac: mac(92), nombre: null, equipo: null, macPrivada: false, tipo: 'a_mano', marca: 'puesta en consola', quien: null, desde: null, motivo: null, puede: true, motivoNo: null },
  { mac: mac(93), nombre: null, equipo: null, macPrivada: true, tipo: 'del_controlador', marca: '', quien: null, desde: null, motivo: null, puede: false, motivoNo: 'La excluyó el controlador por su cuenta: él la quita', textos: { motivoNo: { clave: 'error.bloqueo.del_controlador', datos: {} } } },
];
export const intocables = [{ mac: mac(24), equipo: uid(24), nombre: 'iPad', porque: 'Panel de la casa' }, { mac: mac(7), equipo: uid(7), nombre: 'Servidor Tonatiuh', porque: '' }];
export const versiones = (id) => ({
  leidoNo: id === uid(2) || equipos.find((e) => e.id === id)?.tipo === 'ap' ? null : 'Este equipo no se lee solo: se escribe a mano',
  ...(id === uid(2) || equipos.find((e) => e.id === id)?.tipo === 'ap' ? {} : { textos: { leidoNo: { clave: 'version.no_se_lee', datos: {} } } }),
  escrito: { so: null, version: id === uid(2) ? { quien: 'admin', cuando: hace(60 * 24 * 60) } : null, serie: null },
  datos: id === uid(2) ? Array.from({ length: 60 }, (_, k) => ({ id: uid(2000 + k), equipo: id, campo: k === 1 ? 'serie' : 'version', antes: `15.2(7)E${59 - k}`, despues: `15.2(7)E${60 - k}`, cuando: hace(60 * 24 * (9 * k + 10)), hasta: hace(60 * 24 * (9 * k + 9)), fuente: 'snmp' })) : [],
});
