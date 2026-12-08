// API simulada con estado y una casa inventada más rica que los ejemplos. Respeta el contrato: rutas, roles y PIN salen de openapi.yaml;
// lo que aquí no está, contesta el ejemplo del contrato. PIN de prueba: cualquiera de 4+ cifras, menos 9999 (malo) y 8888 (bloqueado).
import { createHash, randomUUID, randomBytes } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { fileURLToPath } from 'node:url';
import Ajv from 'ajv';
import formatos from 'ajv-formats';
import YAML from 'yaml';
import * as D from './datos.mjs';
import { diferencias } from './diferencias.mjs';
import { construir } from '../src/lib/casa/maqueta.ts';
import { maqueta } from './casa.mjs';

const REPO = fileURLToPath(new URL('../../', import.meta.url));
const api = YAML.parse(readFileSync(`${REPO}contrato/openapi.yaml`, 'utf8'));
const ejemplo = (n) => JSON.parse(readFileSync(`${REPO}contrato/ejemplos/${n}.json`, 'utf8'));
const fijas = (r) => r.split('/').filter((x) => x.startsWith('{')).length;
export const ops = Object.entries(api.paths).flatMap(([ruta, p]) => Object.entries(p).filter(([m]) => m !== 'parameters').map(([m, o]) => ({ ruta, m: m.toUpperCase(), ...o, re: new RegExp(`^${ruta.replace(/\{([^}]+)\}/g, '(?<$1>[^/]+)')}$`) }))).sort((a, b) => fijas(a.ruta) - fijas(b.ruta));

// Como el núcleo: de conectores.yaml, lo que se pide en «Agregar aparato»; lo de la instalación (rutas, go2rtc, syslog.escucha) no sale.
const TEXTOS_ES = YAML.parse(readFileSync(`${REPO}contrato/textos/es.yaml`, 'utf8'));
const conEtiqueta = (nombre, clave) => ({ etiqueta: TEXTOS_ES[clave]?.texto ?? nombre, ...(TEXTOS_ES[clave] ? { textos: { etiqueta: { clave, datos: {} } } } : {}) });
const CONECTORES = YAML.parse(readFileSync(`${REPO}contrato/conectores.yaml`, 'utf8')).conectores, DE_FABRICA = ['descubrimiento', 'host', 'sondas', 'internet', 'velocidad'];
const TIPOS_CON = Object.entries(CONECTORES).map(([id, c]) => ({
  id, version: c.version, fuentes: c.fuentes, reconoce: (c.reconoce ?? []).map(({ marca, modelo }) => ({ marca, modelo })), deFabrica: DE_FABRICA.includes(id), saleAInternet: id === 'velocidad',
  campos: Object.entries(c.configuracion?.recolector ?? {}).filter(([n, t]) => !t.startsWith('ruta') && n !== 'go2rtc' && n !== 'syslog.escucha').map(([nombre, t]) => ({ nombre, ...conEtiqueta(nombre, `conector.campo.${nombre.toLowerCase().replaceAll('.', '_')}`), tipo: t.replace('?', ''), opcional: t.endsWith('?') })),
  secretos: (c.secretos?.recolector ?? []).map((s) => ({ nombre: s.replace('?', ''), ...conEtiqueta(s.replace('?', ''), `conector.secreto.${s.replace('?', '').toLowerCase()}`), opcional: s.endsWith('?') })), tope: c.tope, noSabe: c.noSabe ?? [],
}));
/** Como el núcleo: solo PNG, JPEG o SVG de hasta 2 MB; el tipo se mira en los bytes, no en lo que diga el archivo. */
const tipoImagen = (x) => (x[0] === 0x89 && x.toString('latin1', 1, 4) === 'PNG' ? 'image/png' : x[0] === 0xff && x[1] === 0xd8 ? 'image/jpeg' : /^\s*(<\?xml[^>]*>\s*)?<svg[\s>]/.test(x.toString('utf8', 0, 512)) ? 'image/svg+xml' : null);
const revisaBloque = (id, b) => {
  const t = TIPOS_CON.find((x) => x.id === id) ?? no(404, 'no_existe', 'Ese conector no existe');
  const sobra = Object.keys(b.campos).find((k) => !t.campos.some((c) => c.nombre === k));
  if (sobra) no(400, 'campo', `${sobra} no es válido`, { campo: sobra }, { mensaje: { clave: 'error.conector.campo', datos: { campo: sobra } } });
  const falta = t.campos.find((c) => !c.opcional && !(c.nombre in b.campos));
  if (falta) no(400, 'campo', `${falta.nombre} no es válido`, { campo: falta.nombre }, { mensaje: { clave: 'error.conector.campo', datos: { campo: falta.nombre } } });
  return t;
};
const MAQUETA = maqueta(fileURLToPath(new URL('./casa-ejemplo.yaml', import.meta.url))), CASA = construir(MAQUETA);
class Falla extends Error { constructor(c, codigo, mensaje, detalle, textos) { super(mensaje); Object.assign(this, { c, codigo, detalle, textos }); } }
const no = (c, codigo, m, d, textos) => { throw new Falla(c, codigo, m, d, textos); };

// Como el núcleo: el cuerpo se valida contra el contrato antes de tocar nada.
const ajv = new Ajv({ strict: false, allErrors: true });
formatos(ajv);
const esquema = (x) => { if (Array.isArray(x)) return x.map(esquema); if (!x || typeof x !== 'object') return x; if (x.$ref) return esquema(x.$ref.slice(2).split('/').reduce((o, k) => o[k], api)); const r = Object.fromEntries(Object.entries(x).filter(([k]) => k !== 'nullable' && k !== 'example').map(([k, v]) => [k, esquema(v)])); return x.nullable ? { anyOf: [r, { type: 'null' }] } : r; };
const valida = new Map(ops.filter((o) => o.requestBody?.content?.['application/json']).map((o) => [o.operationId, ajv.compile(esquema(o.requestBody.content['application/json'].schema))]));
// backend/internal/inventario/tipos.go
export const TIPOS = ['internet', 'modem', 'switch', 'controlador', 'ap', 'router', 'camara', 'dvr', 'servidor', 'computadora', 'laptop', 'telefono', 'tableta', 'tv', 'bocina', 'impresora', 'impresora3d', 'lavadora', 'enchufe', 'consola', 'iot', 'otro'];
const REGLAS = ['en_linea', 'internet', 'switch', 'camaras', 'computadora', 'impresora', 'fijo'];
function revisar(n) {
  if ('tipo' in n && !TIPOS.includes(n.tipo)) no(400, 'tipo', `Tipo desconocido: ${n.tipo}`);
  if (n.icono && !TIPOS.includes(n.icono)) no(400, 'icono', `Icono desconocido: ${n.icono}`);
  if (n.rolRed?.regla && !REGLAS.includes(n.rolRed.regla)) no(400, 'regla', 'Regla desconocida');
  for (const f of n.flujos ?? []) if ((f.tipo === 'dahua') !== (f.canal != null) || (f.canal != null && (f.canal < 1 || f.canal > 32))) no(400, 'flujos', 'Flujo inválido: tapo sin canal, o dahua con canal del 1 al 32');
  if ((n.flujos?.length ?? 0) > 16) no(400, 'flujos', 'Hasta 16 flujos por equipo');
}

export function crear() {
  const e = structuredClone({ equipos: D.equipos, enlaces: D.enlaces, diagrama: D.diagrama, puertos: D.puertos, porAprobar: D.porAprobar, respaldos: D.respaldos, revisiones: D.revisiones });
  const acciones = new Map(), prefs = new Map(), sesiones = new Map(), oyentes = new Set(), cola = [];
  let n = 0, disponible = ejemplo('acerca').disponible, importados = 0, antesGrande = false, silencio = false, dura = 1200, duraTarea = 120, fallar = {}, tareaMal = null; const tareas = new Map(); // fallar: operación → [estado, código, mensaje]
  const rafaga = (i) => [['trafico', { cuando: new Date().toISOString(), puertos: D.puertos.map((p) => ({ puerto: p.puerto, entradaBps: i * 1000, salidaBps: i * 500 })) }], ['estado', { equipo: D.uid(12 + (i % 8)), estado: i % 3 ? 'ok' : 'caido', desde: new Date().toISOString() }], ['wifi', { cuando: new Date(Date.now() + i).toISOString(), tipo: 'roaming', objeto: 'iPad', equipo: D.uid(24), de: 'AP Norte', a: 'AP Sur' }], ['puerto', { cuando: new Date().toISOString(), tipo: 'puerto', objeto: 'Gi0/7', equipo: null, de: 'arriba', a: 'abajo' }], ['resumen', D.resumen()]][i % 5];
  const usuarios = [{ id: D.uid(401), usuario: 'admin', nombre: 'Administrador', rol: 'admin', activo: true, ultimaEntrada: D.hace(4) }, { id: D.uid(402), usuario: 'lector', nombre: 'Lectora', rol: 'lector', activo: true, ultimaEntrada: D.hace(96) }];
  const paredes = [{ id: D.uid(501), nombre: 'Pantalla de la sala', idioma: 'es', creada: D.hace(90000), ultima: D.hace(2) }];
  const abiertas = [{ id: D.uid(601), usuario: 'admin', desde: '192.0.2.60', aparato: 'Chromium en Linux', inicio: D.hace(4), ultima: D.hace(0), actual: true }, { id: D.uid(602), usuario: 'lector', desde: '192.0.2.34', aparato: 'Safari en iPad', inicio: D.hace(96), ultima: D.hace(1), actual: false }];
  // Tests send events through /__sim; a page that is still opening its live connection would miss them (audit: tests that depend on a race). A new connection gets the ones from the last 2 s.
  const recientes = [];
  const emitir = (evento, datos) => { const id = ++n; const t = `id: ${id}\nevent: ${evento}\ndata: ${JSON.stringify(datos)}\n\n`; cola.push([id, t]); if (cola.length > 200) cola.shift(); for (const o of oyentes) o.write(t); return id; };
  const DURA = { bounce: 65, guardar: 60, probar_cable: 30, poe_reiniciar: 5, prender: 8 };
  const PASOS = { apagar: ['apagando'], prender: ['prendiendo', 'esperando_enlace'], bounce: ['apagando', 'esperando', 'prendiendo', 'esperando_enlace'], poe_reiniciar: ['apagando', 'esperando', 'prendiendo'], poe_apagar: ['apagando'], poe_prender: ['prendiendo'], probar_cable: ['midiendo'], guardar: ['guardando'] };
  const resumen = () => ({ ...D.resumen(), accion: [...acciones.values()].find((a) => a.fase === 'en_curso') ?? null, plan: [...planes.values()].find((a) => a.fase === 'en_curso') ?? null, tareas: [...tareas.values()] });
  // Como tareas.Registro del núcleo: avisa al empezar, al cambiar de paso y al terminar; solo en memoria.
  const tarea = async (clase, equipo, nombre, quien, hacer, dice) => {
    const x = { id: randomUUID(), tarea: clase, equipo, nombre, fase: 'en_curso', antes: null, despues: null, detalle: '', inicio: new Date().toISOString(), fin: null, duraS: clase === 'luz' ? 10 : 30, ...(clase === 'luz' ? {} : { paso: 'leyendo' }), quien };
    tareas.set(x.id, x); emitir('tarea', x);
    await new Promise((ok) => setTimeout(ok, duraTarea).unref());
    tareas.delete(x.id);
    delete x.paso;
    const fin = (fase, d) => emitir('tarea', { ...x, fase, detalle: d.texto, textos: { detalle: { clave: d.clave, datos: d.datos ?? {} } }, fin: new Date().toISOString() });
    if (tareaMal) { fin('fallo', { texto: tareaMal, clave: 'tarea.fallo', datos: { motivo: tareaMal } }); no(502, 'equipo_no_responde', tareaMal); }
    const r = hacer();
    fin('hecha', dice(r));
    return r;
  };
  const bloqueo = { estado: 'listo', quedan: 4, revisar: false, nombre: null, nunca: false }, bloqueados = D.bloqueados(), cambiosB = [];
  const MOTIVO_BLOQUEO = { no_configurado: ['Bloquear en el Wi-Fi no está configurado en el ejecutor', 'error.bloqueo.no_configurado'], no_contesta: ['El controlador Wi-Fi no contesta', 'error.controlador.no_contesta'], huella: ['La huella SSH del controlador no es la guardada: no se le manda nada', 'error.controlador.huella'], llave: ['El controlador no aceptó la llave de Tonatiuh', 'error.controlador.llave'], rechaza: ['El controlador rechazó la orden', 'error.controlador.rechaza'], ilegible: ['El controlador contestó algo que Tonatiuh no reconoce', 'error.controlador.ilegible'] };
  const AVISOS_BLOQUEO = [['Nunca se guarda en el controlador: si se reinicia, puede perderse', 'bloqueo.aviso.reinicio'], ['No alcanza a lo que entra por Router TP-Link', 'bloqueo.aviso.otros', { nombres: ['Router TP-Link'] }], ['Un aparato que cambia de MAC puede volver a entrar con otra', 'bloqueo.aviso.mac_rotatoria']];
  const macB = (m) => { const c = D.clientes.find((x) => x.mac === m), x = e.equipos.find((y) => y.interfaces.some((i) => i.mac === m)), b = bloqueados.find((y) => y.mac === m); if (!c && !x && !b) no(404, 'no_visto', `${m} no se ha visto en el Wi-Fi`); return { nombre: x?.nombre ?? c?.nombre ?? b?.nombre ?? null, equipo: x?.id ?? null, macPrivada: x?.interfaces.find((i) => i.mac === m)?.macPrivada ?? true, donde: c?.ap ?? x?.interfaces.find((i) => i.mac === m)?.donde ?? null }; };
  const porDondeB = (m) => { const d = macB(m).donde; return { entraPor: !d ? 'no_se_sabe' : d.startsWith('AP') ? 'controlador' : 'cable', por: d }; };
  const avisosB = (m) => [['Nunca se guarda en el controlador: si se reinicia, puede perderse', 'bloqueo.aviso.reinicio'], ['No alcanza a lo que entra por Router TP-Link', 'bloqueo.aviso.otros', { nombres: ['Router TP-Link'] }], ...(macB(m).macPrivada ? [['Un aparato que cambia de MAC puede volver a entrar con otra', 'bloqueo.aviso.mac_rotatoria']] : []), ...(porDondeB(m).entraPor === 'cable' ? [[`Ahora entra por ${macB(m).donde}: bloquearlo no lo saca de ahí`, 'bloqueo.aviso.no_llega', { por: macB(m).donde }]] : [])];
  const noB = (m) => { const q = macB(m), i = D.intocables.find((x) => x.mac === m), t = e.equipos.find((x) => x.id === q.equipo)?.tipo; return bloqueo.estado !== 'listo' ? MOTIVO_BLOQUEO[bloqueo.estado] : i ? [`«${i.nombre}» (${m}) es intocable: no se bloquea`, 'error.bloqueo.intocable', { mac: m, nombre: i.nombre }] : ['modem', 'switch', 'ap', 'router', 'controlador'].includes(t) ? [`«${q.nombre}» es parte de la red: no se bloquea`, 'error.bloqueo.de_la_red', { nombre: q.nombre }] : bloqueados.some((x) => x.mac === m) ? [`${m} ya está bloqueada`, 'error.bloqueo.ya', { mac: m }] : null; };
  const paneles = new Map();
  const misPaneles = (ses) => { const u = ses?.usuario ?? 'admin'; if (!paneles.has(u)) paneles.set(u, { paneles: [], abre: null, maximo: { paneles: 12, piezas: 24, bytes: 65536 } }); return paneles.get(u); };
  const revisaPiezas = (l) => { const ids = new Set(); for (const x of l) { if (ids.has(x.id)) no(400, 'repetida', `Hay dos piezas ${x.id}`); ids.add(x.id); const DE = { camaras: ['camaras'], estados: ['equipos'], cifra: ['metrica'], grafica: ['metrica', 'horas'], puerto: ['puerto'], plano: ['piso'], presencia: ['personas'] }[x.tipo] ?? [], PIDE = { camaras: ['camaras'], cifra: ['metrica'], grafica: ['metrica', 'horas'], puerto: ['puerto'] }[x.tipo] ?? []; if (['camaras'].some((k) => new Set(x[k]).size !== (x[k]?.length ?? 0)) || PIDE.some((k) => x[k] === undefined || (Array.isArray(x[k]) && !x[k].length)) || Object.keys(x).some((k) => !['id', 'tipo', 'ancho', 'alto', 'titulo', ...DE].includes(k))) no(400, 'pieza', `A la pieza ${x.id} le falta o le sobra algo`); } };
  const ZONA = 'UTC', programadas = D.programadas();
  // 1.17: el TP-Link. Sus clientes salen con la bandera `tplink` de /__sim; su fuente, «ok», «ocupado» o «bloqueado».
  let tplinkSim = false, tplinkFuente = 'ok', ewcSinDatos = false, conectorCerca = false; // 1.21: conectorCerca agrega el hallazgo conector_cerca_tope // 1.17: sin datos del EWC, la lista lleva solo los del TP-Link (o 503 si tampoco hay)
  const TPLINK = [
    { mac: '00:00:5e:00:53:a1', nombre: 'Portátil invitada', ip: '192.0.2.150', banda: '5 GHz', mbps: 574, cableado: false, invitado: true, bajadaBps: 2400000, subidaBps: 310000 },
    { mac: '00:00:5e:00:53:a2', nombre: 'Impresora de visita', ip: '192.0.2.151', banda: null, mbps: 0.5, cableado: true, invitado: false, bajadaBps: 12000, subidaBps: 3000 },
  ];
  const sinIpPared = (l, ses) => (ses?.rol === 'pared' ? l.map((c) => ({ ...c, ip: null })) : l); // revisión de 1.17
  const SSID_TPLINK = { '2.4 GHz': 'MiRed', '5 GHz': 'MiRed' }; // 1.19: de su configuración Wi-Fi, por banda (la contraseña nunca sale)
  const deTplink = (t) => ({ mac: t.mac, equipo: null, nombre: t.nombre, ip: t.ip, ap: 'TP-Link', ssid: t.banda ? SSID_TPLINK[t.banda] : null, banda: t.banda, canal: null, rssi: null, snr: null, mbps: t.mbps, desde: D.hace(50), calidad: null, via: 'tplink', bloqueable: false });
  const TPLINK_FUENTE = {
    ok: () => ({ id: 'tplink', estado: 'ok', ultimaBuena: D.hace(2), error: null, cadaS: 900 }),
    ocupado: () => ({ id: 'tplink', estado: 'aviso', ultimaBuena: D.hace(12), error: 'Hay otra sesión de administrador abierta en el TP-Link: no se expulsa; se reintenta en la siguiente vuelta', cadaS: 900, textos: { error: { clave: 'tplink.ocupado', datos: {} } } }),
    sesionPropia: () => ({ id: 'tplink', estado: 'aviso', ultimaBuena: D.hace(20), error: 'La sesión anterior de Tonatiuh en el TP-Link no se cerró: no se abre otra hasta que el aparato la caduque', cadaS: 900, textos: { error: { clave: 'tplink.sesion_propia', datos: {} } } }),
    rechazo: () => ({ id: 'tplink', estado: 'caido', ultimaBuena: D.hace(60), error: 'El TP-Link rechazó la entrada (la contraseña o el protocolo): no se reintenta hasta que cambien los secretos', cadaS: 900, textos: { error: { clave: 'tplink.rechazo', datos: {} } } }), // 1.18: el 403 al entrar
    contrasena: () => ({ id: 'tplink', estado: 'caido', ultimaBuena: D.hace(90), error: 'El TP-Link no aceptó el usuario o la contraseña: no se reintenta hasta que cambien los secretos', cadaS: 900, textos: { error: { clave: 'tplink.contrasena', datos: {} } } }),
    bloqueado: () => ({ id: 'tplink', estado: 'caido', ultimaBuena: D.hace(40), error: 'El TP-Link bloqueó la entrada por demasiados intentos (2 h): no se reintenta hasta que pase', cadaS: 900, textos: { error: { clave: 'tplink.bloqueado', datos: {} } } }),
  };
  // Calidad 1.17: umbrales fijos y gana la peor; con una sola, esa.
  const nivelDe = (v, buena, regular) => (v == null ? null : v >= buena ? 'buena' : v >= regular ? 'regular' : 'mala');
  const peor = (a, b) => ['mala', 'regular', 'buena'].find((x) => x === a || x === b) ?? null;
  const ficha = (m, horas, pared) => {
    const c = D.clientes.find((x) => x.mac === m), t = tplinkSim ? TPLINK.find((x) => x.mac === m) : null, eqx = e.equipos.find((x) => x.interfaces.some((i) => i.mac === m));
    if (!c && !t && !eqx) no(404, 'no_existe', 'No se ha visto esa MAC'); // error.wifi.no_visto
    const fin = Date.now(), ini = fin - horas * 36e5, iso = (x) => new Date(x).toISOString(), menos = (v, d) => (v == null ? null : v - d);
    const r = nivelDe(c?.rssi, -67, -75), sn = nivelDe(c?.snr, 25, 15), otro = c && (c.ap === 'AP Sur' ? 'AP Norte' : 'AP Sur');
    const ahora = !c && t ? { ssid: t.banda ? SSID_TPLINK[t.banda] : null, ap: 'TP-Link', banda: t.banda, canal: null, rssi: null, snr: null, mbps: t.mbps, ip: pared ? null : t.ip, conectadoDesde: D.hace(50), protocolo: null, flujos: null, vlan: null, autenticacion: null, calidad: { nivel: null, porRssi: null, porSnr: null } } : c ? { ssid: c.ssid, ap: c.ap, banda: c.banda, canal: c.canal, rssi: c.rssi, snr: c.snr, mbps: c.mbps, ip: pared ? null : c.ip, conectadoDesde: c.desde, protocolo: c.banda === '5 GHz' ? '802.11ax' : c.banda ? '802.11n' : null, flujos: c.banda === '5 GHz' ? 2 : c.banda ? 1 : null, vlan: pared ? null : 10, autenticacion: pared ? null : 'WPA2-PSK', calidad: { nivel: peor(r, sn), porRssi: r, porSnr: sn } } : null;
    const historia = pared || !c ? null : {
      desde: iso(ini), hasta: iso(fin), cambiosAp: [{ cuando: iso(fin - 5 * 36e5), de: otro, a: c.ap }], desconexiones: [{ desde: iso(fin - 9 * 36e5), hasta: iso(fin - 9 * 36e5 + 20 * 6e4) }], huecos: [{ desde: iso(fin - 14 * 36e5), hasta: iso(fin - 13 * 36e5) }],
      senal: c.rssi == null ? [] : [{ desde: iso(ini), hasta: iso(fin - 14 * 36e5), ap: otro, rssi: menos(c.rssi, 8), snr: menos(c.snr, 6) }, { desde: iso(fin - 13 * 36e5), hasta: iso(fin - 5 * 36e5), ap: otro, rssi: menos(c.rssi, 5), snr: menos(c.snr, 4) }, { desde: iso(fin - 5 * 36e5), hasta: iso(fin), ap: c.ap, rssi: c.rssi, snr: c.snr }],
    };
    const tplink = t ? { ip: pared ? null : t.ip, nombre: t.nombre, banda: t.banda, cableado: t.cableado, invitado: t.invitado, rssi: null, nota: 'El TP-Link no da la señal', bajadaBps: t.bajadaBps, subidaBps: t.subidaBps, leido: D.hace(3), textos: { nota: { clave: 'tplink.sin_senal', datos: {} } } } : null;
    const donde = eqx?.interfaces.find((i) => i.mac === m)?.donde ?? '';
    return { mac: m, equipo: c?.equipo ?? eqx?.id ?? null, nombre: c?.nombre ?? eqx?.nombre ?? t?.nombre ?? null, conexion: c ? 'wifi' : t ? 'tplink' : donde.startsWith('Gi') ? 'cable' : 'ninguna', bloqueable: !!c, ahora, tplink, historia };
  };
  // Siguientes veces, como las da el núcleo: en la hora de la casa (sin horario de verano: −6).
  const simulaHora = (x, c) => {
    const DIA = ['domingo', 'lunes', 'martes', 'miercoles', 'jueves', 'viernes', 'sabado'], ahora = Date.now(), siguientes = [];
    if (c.tipo === 'una') { const t = Date.parse(`${c.fecha}T${c.hora}:00Z`); if (t > ahora) siguientes.push(new Date(t).toISOString()); }
    else for (let d = 0; d < 40 && siguientes.length < 5; d++) { const dia = new Date(ahora + d * 864e5), t = Date.parse(`${dia.toISOString().slice(0, 10)}T${c.hora}:00Z`); if (t > ahora && (c.dias ?? []).includes(DIA[dia.getUTCDay()])) siguientes.push(new Date(t).toISOString()); }
    const no_ = x.protegido?.bloquea.length || ['Gi0/8', 'Gi0/2'].includes(x.puerto) ? `En ${x.puerto} no se programa nada: está protegido` : null;
    return { siguientes, aviso: no_ ? null : avisoDe(x), motivoNo: no_ };
  };
  // Cámaras: lo último que contestó a WS-Discovery; buscar otra vez, a lo más una por minuto.
  const camarasVistas = () => ({ cuando: D.hace(30), datos: [{ ip: '192.0.2.40', mac: '00:00:5e:00:53:40', puerto: 80, nombre: 'Camara patio', hardware: 'IPC-EJEMPLO', equipo: null, visto: D.hace(30) }, { ip: '192.0.2.24', mac: D.mac(14), puerto: 80, nombre: 'Cámara Entrada', hardware: 'EJ-CAM2', equipo: D.uid(14), visto: D.hace(30) }] });
  let descubiertas = camarasVistas(), ultimaBusqueda = 0;
  // Agentes: uno ya publica en el servidor; la contraseña solo sale en el alta y al rotar, y aquí no se guarda.
  const temaDe = (u) => `tonatiuh/agente/${u}/estado`, usuarioDe = (id) => `agente-${id.replaceAll('-', '')}`; // 1.20: el id entero, 32 cifras
  const agentes = new Map([[D.uid(7), { usuario: usuarioDe(D.uid(7)), tema: temaDe(usuarioDe(D.uid(7))), creado: D.hace(60 * 24 * 20), rotado: null, ultimo: D.hace(1), descartados: 3, broker: 'aplicado' }]]);
  // Acuse del broker (revisión de 1.14): lo nuevo queda «pendiente» hasta `broker: 'aplicado'` en /__sim, que también saca a los revocados.
  const acusar = () => { for (const [k, a] of agentes) { if (a.revocado) agentes.delete(k); else a.broker = 'aplicado'; } };
  const conClave = (a) => ({ usuario: a.usuario, contrasena: randomBytes(30).toString('base64url'), tema: a.tema, puerto: 8883, broker: a.broker });
  const SIN_PRUEBA = { fabricante: null, modelo: null, version: null, serie: null, perfiles: [], elegido: null };
  const planes = new Map(), pegado = new Set(), auditorias = D.auditoria(), sotano = structuredClone(D.puertosSotano);
  let switches = false, sotanoLee = false, sotanoSinCdp = false;
  // 0.1: primer arranque (código de un uso ABCD2345; 5 fallas lo topan) y el host, Raspberry o no. Con `primerArranque` en /__sim queda pendiente.
  const arranque = { pendiente: false, fallas: 0, ficha: null }; let host = { esRaspberry: true };
  // 0.2: «Agregar aparato». Los tipos salen de conectores.yaml como en el núcleo; los bloques, en memoria. Con `pruebaMal` en /__sim la prueba falla con ese texto; `duraPrueba`, cuánto tarda.
  const bloques = new Map([['ipp', { id: 'ipp', campos: { 'impresora.url': 'http://192.0.2.76:631/ipp/print' }, secretos: {}, cambiado: D.hace(60 * 24 * 3), quien: 'admin', rearme: { estado: 'al_dia', cambiado: D.hace(60 * 24 * 3), armado: D.hace(60 * 24 * 3), error: null } }], ['cisco-ios', { id: 'cisco-ios', campos: { 'switch.host': '192.0.2.12' }, secretos: { SW_USUARIO: true, SW_AUTH: true, SW_PRIV: true }, cambiado: D.hace(60 * 24 * 9), quien: 'admin', rearme: { estado: 'al_dia', cambiado: D.hace(60 * 24 * 9), armado: D.hace(60 * 24 * 9), error: null } }]]);
  let pruebaMal = null, duraPrueba = 400, probando = false;
  // 0.2: «Pared» con el plano de cada casa. La geometría es de esta instancia (importar la cambia); los fondos, por piso, en memoria. `sinPlano` en /__sim: una casa sin pisos.
  const casa = { maqueta: MAQUETA, armada: CASA }, fondos = new Map(), medidas = new Map(); // medidas: piso → [anchoCm, fondoCm], de los pisos hechos desde cero
  const ponerFondo = (piso, x) => {
    if (!casa.maqueta.pisos.some((p) => p.id === piso)) no(404, 'no_existe', 'Ese piso no existe', undefined, { mensaje: { clave: 'error.plano.piso', datos: {} } });
    if (x.length > 2097152) no(400, 'fondo_grande', 'La imagen pasa de 2 MB', undefined, { mensaje: { clave: 'error.plano.fondo_grande', datos: {} } });
    const tipo = x.length ? tipoImagen(x) : null;
    if (!tipo) no(400, 'fondo_tipo', 'Solo PNG, JPEG o SVG', undefined, { mensaje: { clave: 'error.plano.fondo_tipo', datos: {} } });
    const png = tipo === 'image/png' && x.length > 24, meta = { tipo, bytes: x.length, ancho: png ? x.readUInt32BE(16) : null, alto: png ? x.readUInt32BE(20) : null, cambiado: new Date().toISOString() };
    fondos.set(piso, { meta, bytes: x });
    return meta;
  };
  /** El terreno alcanza al piso más grande (y a los cuartos que haya). */
  const conTerreno = (pisos) => ({ terreno: [Math.max(100, ...pisos.map((x) => medidas.get(x.id)?.[0] ?? casa.maqueta.terreno[0] ?? 0)), Math.max(100, ...pisos.map((x) => medidas.get(x.id)?.[1] ?? casa.maqueta.terreno[1] ?? 0))], pisos });
  const ponerMaqueta = (m) => { casa.maqueta = m; casa.armada = construir(m); for (const k of fondos.keys()) if (!m.pisos.some((p) => p.id === k)) fondos.delete(k); }; // contrato 1.12: con `switches` en /__sim hay un segundo switch, «sotano»; con `sotanoLee`, solo se lee
  const SOLO = (c) => [`En «${c}» por ahora no hay planes de puerto: solo en el principal`, { clave: 'error.switch.solo_acciones', datos: { clave: c } }];
  const LEE = ['Este switch solo se lee: el ejecutor no lo tiene configurado para escribir', { clave: 'accion.motivo_no.sin_escritura', datos: {} }];
  const SIN_CDP = ['No se escribe en este switch: no se pudo leer su tabla CDP y no se sabe cuál puerto es el enlace con otro switch', { clave: 'accion.motivo_no.sin_cdp', datos: {} }];
  let planMal = false, sinVivo = false;
  const puertoDe = (n) => e.puertos.find((y) => y.puerto === decodeURIComponent(n)) ?? no(404, 'no_existe', 'Ese puerto no existe');
  const prohibido = (x) => (['Gi0/8', 'Gi0/2'].includes(x.puerto) ? 'En este puerto no se aplican plantillas' : null);
  const bloque = (puerto, l) => (l.length ? ['configure terminal', `interface GigabitEthernet${puerto.slice(2)}`, ...l, 'end'] : []);
  const simula = (x, id, descripcion, vlan, ahora) => {
    const quitar = { 'switchport mode access': 'no switchport mode', 'switchport nonegotiate': 'no switchport nonegotiate', 'storm-control broadcast level 5.00': 'no storm-control broadcast level', 'spanning-tree portfast edge': 'no spanning-tree portfast edge', 'spanning-tree bpduguard enable': 'no spanning-tree bpduguard', 'power inline static': 'power inline auto' };
    const R = (rid, hace, que, comando, antes, estado, motivo = null) => ({ id: rid, hace, que, comando, antes, despues: comando, estado, motivo, textos: { que: { clave: `plantilla.renglon.${rid}`, datos: {} }, ...(motivo ? { motivo: { clave: 'planpuerto.motivo.heredado', datos: {} } } : {}) } });
    const M = (rid, que, comando) => R(rid, 'a_mano', que, comando, null, pegado.has(rid) ? 'ya_esta' : 'cambia');
    const des = R('descripcion', 'tonatiuh', 'Descripción', `description ${descripcion}`, x.descripcion ? `description ${x.descripcion}` : null, x.descripcion === descripcion ? 'ya_esta' : 'cambia');
    const pc = id === 'pc', sinPoe = !x.poe || x.poe.estado === 'apagado';
    const renglones = pc ? [des, pegado.has('modo') ? R('modo', 'a_mano', 'Modo de acceso', 'switchport mode access', null, 'ya_esta') : R('modo', 'a_mano', 'Modo de acceso', 'switchport mode access', null, 'no_se_sabe', 'Puede venir de una regla general o de una plantilla del propio switch'), R('vlan', 'tonatiuh', 'VLAN', `switchport access vlan ${vlan}`, `switchport access vlan ${x.vlan}`, x.vlan === vlan ? 'ya_esta' : 'cambia'), M('negociar', 'No negociar troncal', 'switchport nonegotiate'), R('poe', 'tonatiuh', 'Energía (PoE)', 'power inline never', sinPoe ? 'power inline never' : null, sinPoe ? 'ya_esta' : 'cambia'), M('tormenta', 'Freno a tormentas de difusión', 'storm-control broadcast level 5.00'), M('portfast', 'Red al conectarse (portfast)', 'spanning-tree portfast edge'), M('bpduguard', 'Protección contra lazos (bpduguard)', 'spanning-tree bpduguard enable'), R('prender', 'tonatiuh', 'Prender el puerto', 'no shutdown', x.estado === 'apagado' ? 'shutdown' : null, x.estado === 'apagado' ? 'cambia' : 'ya_esta')]
      : [des, M('poe', 'Energía (PoE)', 'power inline static'), M('tormenta', 'Freno a tormentas de difusión', 'storm-control broadcast level 5.00'), M('portfast', 'Red al conectarse (portfast)', 'spanning-tree portfast edge')];
    const falta = renglones.filter((r) => r.hace === 'a_mano' && r.estado !== 'ya_esta').map((r) => r.comando), corta = renglones.some((r) => r.id === 'poe' && r.estado !== 'ya_esta');
    const avisos = [...(ahora ? [] : [['La configuración es de hace 4 días: puede no ser la de ahora', 'vieja', { n: 4 }]]), ...(corta ? [['Puede cortarle la energía a lo que está conectado: en este switch no se sabe', 'energia', {}]] : []), ...(x.vecino ? [[`Ahí está ${x.vecino.nombre}: se espera hasta 300 s a que vuelva; si no, se regresa todo`, 'vecino', { vecino: x.vecino.nombre, n: 300 }]] : [['No hay nada conectado: solo se comprueba lo escrito', 'sin_vecino', {}]]), ['No se guarda en el switch: guardar es aparte', 'sin_guardar', {}]];
    if (renglones.every((r) => r.estado === 'ya_esta')) avisos.length = 0;
    const huella = Buffer.from(JSON.stringify([x.puerto, id, descripcion, vlan, x.descripcion, x.vlan, x.estado, x.poe?.estado])).toString('base64').slice(-60);
    return { puerto: x.puerto, plantilla: id, huella: ahora ? huella : null, origen: ahora ? 'ahora' : 'respaldo', respaldo: ahora ? null : '20261129-120003', leido: ahora ? D.hace(0) : D.hace(60 * 24 * 4), renglones, copiar: bloque(x.puerto, falta), inverso: bloque(x.puerto, [...falta].reverse().map((c) => quitar[c])), corta, esperaS: corta ? 300 : 120, vecino: x.vecino ? { tipo: 'cdp', nombre: x.vecino.nombre } : null, avisos: avisos.map((a) => a[0]), textos: Object.fromEntries(avisos.map((a, i) => [`avisos.${i}`, { clave: `planpuerto.aviso.${a[1]}`, datos: a[2] }])) };
  };
  const ofrece = (y) => {
    const falta = y.renglones.some((r) => r.hace === 'a_mano' && r.resultado !== 'quedo'), porPrender = y.renglones.some((r) => r.id === 'prender' && r.resultado === 'pendiente'), corre_ = y.fase === 'en_curso';
    const hizo = y.renglones.some((r) => r.hace === 'tonatiuh' && r.cuando), malo = y.fase === 'fallo' || y.fase === 'revisar';
    const no_ = (que) => y.cerrado ? ['Ya se dio por bueno', 'planpuerto.motivo.cerrado'] : que === 'regresar' ? (malo ? null : ['No quedó nada por regresar', 'planpuerto.motivo.nada_que_regresar']) : que === 'darPorBueno' ? (malo || (y.fase === 'hecha' && hizo) ? null : ['No quedó nada por regresar', 'planpuerto.motivo.nada_que_regresar']) : malo ? ['Primero hay que regresarlo o darlo por bueno', 'planpuerto.motivo.sin_resolver'] : que === 'deshacer' && y.fase === 'hecha' && !hizo ? ['Tonatiuh no cambió nada que regresar', 'planpuerto.motivo.nada_hecho'] : corre_ ? ['El plan todavía corre', 'planpuerto.motivo.corre'] : y.fase !== 'hecha' ? ['El puerto cambió después', 'planpuerto.motivo.cambio'] : que === 'comprobar' ? (y.renglones.some((r) => r.hace === 'a_mano') ? null : ['No hay nada que comprobar', 'planpuerto.motivo.nada_pegado']) : que === 'prender' ? (!porPrender ? ['El puerto ya está prendido', 'planpuerto.motivo.ya_prendido'] : falta ? ['Falta comprobar lo que se pega, o prender de todos modos', 'error.plan.falta_comprobar'] : null) : null;
    y.puede = []; y.noPuede = [];
    for (const que of ['comprobar', 'prender', 'deshacer', 'regresar', 'darPorBueno']) { const m = no_(que); if (m) y.noPuede.push({ que, motivo: m[0], textos: { motivo: { clave: m[1], datos: {} } } }); else y.puede.push(que); }
  };
  const corre = (y, pasos, dice, fin = 'hecha') => {
    if (ocupado()) no(409, 'ocupado', 'Hay otra acción en curso');
    planes.set(y.id, y);
    Object.assign(y, { fase: 'en_curso', paso: pasos[0]?.[0] ?? 'aplicando', fin: null, inicio: new Date().toISOString(), detalle: '' }); ofrece(y); emitir('plan', y);
    const copia = structuredClone(y), { inicio } = y, cada = dura / Math.max(1, pasos.length);
    const da = (i) => setTimeout(() => {
      if (y.fase !== 'en_curso' || y.inicio !== inicio) return; // se cortó a la mitad, y quizá ya corre otra vez
      const [paso, renglon, f] = pasos[i] ?? [];
      const mal = f?.() === 'mal';
      if (!mal && i + 1 < pasos.length) { Object.assign(y, { paso: pasos[i + 1][0], renglon: pasos[i + 1][1] }); emitir('plan', y); return da(i + 1); }
      void paso; void renglon;
      if (mal) for (const r of y.renglones) if (r.resultado === 'quedo' && r.hace === 'tonatiuh' && r.cuando) r.resultado = 'se_deshizo';
      Object.assign(y, { fase: mal ? 'deshecha' : fin, paso: null, renglon: null, fin: new Date().toISOString(), detalle: mal ? '«Descripción» no quedó: se regresó todo' : dice() }); ofrece(y); emitir('plan', y);
    }, cada).unref();
    da(0);
    return copia;
  };
  const ocupado = () => [...acciones.values(), ...planes.values()].some((a) => a.fase === 'en_curso');
  // 1.20: el grupo automático «Dispositivos comunes», como el núcleo: debajo de los demás, con los equipos personales sin Nodo; no se guarda.
  const AUTO = '00000000-0000-4000-8000-00000000c0e5', PERSONAL = ['telefono', 'tableta', 'computadora', 'laptop'];
  const diag = () => {
    const gs = e.diagrama.grupos, con = new Set(e.diagrama.nodos.map((n) => n.equipo));
    const equipos = e.equipos.filter((x) => x.etapa !== 'retirado' && !con.has(x.id) && PERSONAL.includes(x.tipo)).sort((a, b) => a.nombre.localeCompare(b.nombre)).map((x) => x.id);
    const x0 = gs.length ? Math.min(...gs.map((g) => g.x)) : 0, x1 = gs.length ? Math.max(...gs.map((g) => g.x + g.ancho)) : 400, y = Math.max(0, ...gs.map((g) => g.y + g.alto), ...e.diagrama.nodos.map((n) => n.y + 60)) + 60; // debajo de todo, también de los nodos sueltos: si no, se enciman
    return { ...e.diagrama, enlaces: e.enlaces, grupos: [...gs, { id: AUTO, titulo: 'Dispositivos comunes', color: '#918B7E', x: x0, y, ancho: Math.max(400, x1 - x0), alto: 0, automatico: true, equipos, textos: { titulo: { clave: 'diagrama.grupo.comunes', datos: {} } } }] };
  };
  /** Como el núcleo, solo con los equipos: se casan por id; lo que el archivo no trae se retira. */
  const avisoPorConfirmar = (n) => ({ mensaje: n === 1 ? '1 programada tiene aviso: entra desactivada y se confirma con PIN en Programadas' : `${n} programadas tienen aviso: entran desactivadas y se confirman con PIN en Programadas`, textos: { mensaje: { clave: 'importar.aviso.por_confirmar', datos: { n } } } });
  /** Como el núcleo: lo nuevo entra, lo que cambia se pone y lo que quita se retira (con su historia). */
  const aplicar = (a, s) => {
    const nuevo = new Map(a.datos.equipos.map((x) => [x.id, x]));
    for (const x of s.agrega.filter((c) => c.objeto === 'equipo')) e.equipos.push(structuredClone(nuevo.get(x.id)));
    for (const x of s.cambia.filter((c) => c.objeto === 'equipo')) { const y = e.equipos.find((z) => z.id === x.id); if (y) tocar(y, Object.fromEntries(x.campos.map((k) => [k, structuredClone(nuevo.get(x.id)[k])]))); }
    for (const x of s.quita.filter((c) => c.objeto === 'equipo')) { const y = e.equipos.find((z) => z.id === x.id); if (y) tocar(y, { etapa: 'retirado' }); }
  };
  const simular = (a, con = false) => {
    if (a.formato > 1) no(409, 'mas_nueva', `Es de Tonatiuh ${a.tonatiuh?.version ?? '?'} (formato ${a.formato}), más nueva que esta (2026.12.02-abc1234def): pon esta al día antes de importarlo`);
    if (!Array.isArray(a.datos?.equipos) || !a.tonatiuh) no(400, 'formato', 'No es un archivo exportado de Tonatiuh, o está dañado');
    const hay = new Map(e.equipos.map((x) => [x.id, x])), ids = new Set(a.datos.equipos.map((x) => x.id)), de = (x, campos = []) => ({ objeto: 'equipo', id: x.id, nombre: x.nombre, campos });
    const nuevos = a.datos.equipos.filter((x) => !hay.has(x.id)), n = a.datos.programadas?.length ?? 0;
    // 1.16: con la bandera, cada programada que entra o cambia trae su detalle; con aviso entra por confirmar.
    const progs = !con ? [] : (a.datos.programadas ?? []).flatMap((p) => {
      const y = programadas.find((z) => z.id === p.id), campos = y ? ['accion', 'puerto', 'valor', 'cuando'].filter((k) => JSON.stringify(p[k]) !== JSON.stringify(y[k])) : [];
      if (y && !campos.length) return [];
      const x = e.puertos.find((z) => z.puerto === p.puerto), aviso = x ? avisoDe(x) : null;
      return [{ nuevo: !y, c: { objeto: 'programada', id: p.id, nombre: `${p.accion} en ${p.puerto}`, campos, programada: { switch: p.switch ?? 'switch', accion: p.accion, puerto: p.puerto, valor: p.valor ?? null, cuando: p.cuando, zona: p.zona ?? ZONA, aviso, entra: aviso ? 'por_confirmar' : 'activa' } } }];
    }), porConfirmar = progs.filter((x) => x.c.programada.entra === 'por_confirmar').length;
    const conflictos = nuevos.flatMap((x) => x.interfaces.flatMap((i) => { const y = e.equipos.find((z) => ids.has(z.id) && z.id !== x.id && z.interfaces.some((j) => j.mac === i.mac)); return y ? [{ ...de(x, ['interfaces.mac']), mensaje: `La MAC ${i.mac} ya es de «${y.nombre}»`, textos: { mensaje: { clave: 'importar.conflicto.mac', datos: { mac: i.mac, de: y.nombre } } } }] : []; }));
    return {
      huella: createHash('sha256').update(JSON.stringify(a) + con + importados).digest('hex'), desde: { formato: a.formato, version: a.tonatiuh.version, contrato: a.tonatiuh.contrato, exportado: a.exportado, quien: a.quien }, convertido: false,
      agrega: [...nuevos.map((x) => de(x)), ...progs.filter((x) => x.nuevo).map((x) => x.c)],
      cambia: a.datos.equipos.filter((x) => hay.has(x.id)).map((x) => de(x, ['nombre', 'tipo', 'notas', 'etiquetas', 'etapa', 'lugar'].filter((k) => JSON.stringify(x[k]) !== JSON.stringify(hay.get(x.id)[k])))).filter((x) => x.campos.length).concat(progs.filter((x) => !x.nuevo).map((x) => x.c)),
      quita: e.equipos.filter((x) => !ids.has(x.id) && x.etapa !== 'retirado').map((x) => de(x)),
      conflictos, conProgramadas: con, programadas: n,
      avisos: [...(porConfirmar ? [avisoPorConfirmar(porConfirmar)] : []), ...nuevos.filter((x) => x.flujos?.length).map((x) => ({ mensaje: `«${x.nombre}» es nuevo y tiene video: falta su contraseña`, textos: { mensaje: { clave: 'importar.aviso.camara', datos: { nombre: x.nombre } } } })), ...(n && !con ? [{ mensaje: `Trae ${n} programadas: escriben en la red cuando les toque. Ni ellas ni las de aquí se tocan si no las pides`, textos: { mensaje: { clave: 'importar.aviso.programadas', datos: { n } } } }] : [])],
    };
  };
  const eq = (id) => e.equipos.find((x) => x.id === id) ?? no(404, 'no_existe', 'Ese equipo no existe');
  const tocar = (x, cambios) => { Object.assign(x, cambios, { revision: x.revision + 1 }); emitir('inventario', { objeto: 'equipo', id: x.id, revision: x.revision }); return x; };
  const config = (id) => D.CONFIGS[id] ?? no(404, 'no_existe', 'Ese respaldo no existe');
  const base = (c) => ({ etapa: 'aprobado', fabricante: '', modelo: '', dueno: '', notas: '', estado: 'desconocido', estadoDesde: null, lugar: null, vigilancia: null, rolRed: null, flujos: [], reemplazaA: null, revision: 1, icono: c.tipo, serie: '', softwareSO: '', softwareVersion: '', compra: '', garantia: '', garantiaDias: null, etiquetas: [], documentos: [], softwareLeido: null, ...c });

  // Al lector no le llegan serie ni documentos.
  const sinFicha = (ses) => (x) => { if (ses?.rol !== 'lector') return x; const q = ({ serie: _s, documentos: _d, ...r }) => ({ ...r, ...(r.softwareLeido ? { softwareLeido: { ...r.softwareLeido, serie: null } } : {}) }); return x.datos ? { ...x, datos: x.datos.map(q) } : q(x); };
  const avisoDe = (x) => x.protegido?.aviso ?? (x.vecino ? `Deja sin red a ${x.vecino.nombre} y a sus clientes.` : null);
  const conocidas = () => new Set([...e.equipos.flatMap((x) => x.interfaces.map((i) => i.mac)), ...e.porAprobar.map((x) => x.mac), ...D.clientes.map((x) => x.mac)]);

  const H = {
    casaResumen: resumen, presencia: () => D.presencia,
    maqueta: () => casa.maqueta,
    casaPisos: () => casa.maqueta.pisos.map(({ id, titulo }, i) => ({ id, titulo, alturaCm: 260, anchoCm: medidas.get(id)?.[0] ?? null, fondoCm: medidas.get(id)?.[1] ?? null, ...(fondos.has(id) ? { fondo: fondos.get(id).meta } : {}), muros: casa.armada.pisos[i].muros.map((m) => [...m.a, ...m.b]), cuartos: casa.armada.pisos[i].salas.map((c) => { const xs = c.poligono.map((v) => v[0]), ys = c.poligono.map((v) => v[1]), [x, y] = [Math.min(...xs), Math.min(...ys)]; return { nombre: c.nombre, x, y, ancho: Math.max(...xs) - x, fondo: Math.max(...ys) - y, ...(c.poligono.length > 4 ? { puntos: c.poligono } : {}) }; }) })),
    presenciaLinea: () => { const ya = (m) => new Date(Date.now() - m * 6e4).toISOString(); /* con la hora de ahora: si no, tras unos minutos sale otro hueco al final */ return [{ desde: ya(1440), hasta: ya(800), enCasa: true, piso: 'p1' }, { desde: ya(800), hasta: ya(600), enCasa: false, piso: null } /* 1.16: de 600 a 330 min no hubo lectura: hueco */, { desde: ya(330), hasta: ya(0), enCasa: true, piso: 'pb' }]; },
    diagrama: diag,
    guardarDiagrama: ({ b }) => { const aqui = b.nodos.filter((n) => n.grupo === AUTO).map((n) => e.equipos.find((x) => x.id === n.equipo)); if (aqui.some((x) => x && !PERSONAL.includes(x.tipo) && x.tipo !== 'otro')) no(400, 'solo_comunes', 'Ese grupo se llena solo con equipos personales (y los sin clasificar que se ven por Wi-Fi)'); /* 1.21: el código que decidió el Arquitecto; sin textos, para probar que basta el código */ if (b.revision !== e.diagrama.revision) no(409, 'conflicto', 'Alguien guardó antes', { actual: diag() }); Object.assign(e.diagrama, { nodos: b.nodos.filter((n) => n.grupo !== AUTO), grupos: b.grupos.filter((g) => !g.automatico && g.id !== AUTO), revision: e.diagrama.revision + 1 }); emitir('inventario', { objeto: 'diagrama', id: 'principal', revision: e.diagrama.revision }); return diag(); },
    crearEnlace: ({ b }) => { const x = { id: randomUUID(), ...b, origen: 'manual', mbps: null }; e.enlaces.push(x); return x; },
    editarEnlace: ({ b, p }) => Object.assign(e.enlaces.find((x) => x.id === p.enlace) ?? no(404, 'no_existe', 'No existe'), b),
    borrarEnlace: ({ p }) => { e.enlaces = e.enlaces.filter((x) => x.id !== p.enlace); },
    clientesWifi: ({ q, ses }) => sinIpPared([...(ewcSinDatos ? (tplinkSim ? [] : no(503, 'sin_datos', 'El controlador Wi-Fi todavía no ha dado datos')) : D.clientes), ...(tplinkSim ? TPLINK.map(deTplink) : [])].filter((c) => !q.get('ap') || c.ap === q.get('ap')), ses),
    fichaWifi: ({ p, q, ses }) => ficha(decodeURIComponent(p.mac), Number(q.get('horas') ?? 24), ses?.rol === 'pared'), aps: () => D.listaAps, vecinos: () => D.vecinos, mapaDistancia: () => D.mapa, sinIdentificar: ({ ses }) => sinIpPared(D.clientes.filter((c) => !c.equipo), ses),
    switch: () => ({ ...D.sw(), puertos: e.puertos }),
    agente: ({ p }) => agentes.get(p.equipo) ?? no(404, 'no_hay', 'Este equipo no tiene agente'),
    crearAgente: ({ p }) => { if (agentes.has(p.equipo)) no(409, 'ya', 'Este equipo ya tiene agente: rota su contraseña o revócalo'); const u = usuarioDe(p.equipo), a = { usuario: u, tema: temaDe(u), creado: new Date().toISOString(), rotado: null, ultimo: null, descartados: 0, broker: 'pendiente' }; agentes.set(p.equipo, a); return conClave(a); },
    rotarAgente: ({ p }) => { const a = agentes.get(p.equipo) ?? no(404, 'no_hay', 'Este equipo no tiene agente'); a.rotado = new Date().toISOString(); a.broker = 'pendiente'; return conClave(a); },
    revocarAgente: ({ p }) => { const a = agentes.get(p.equipo); if (!a || a.revocado) no(404, 'no_hay', 'Este equipo no tiene agente'); Object.assign(a, { revocado: new Date().toISOString(), broker: 'pendiente' }); return { broker: a.broker }; },
    camarasDescubiertas: () => descubiertas,
    descubrirCamaras: () => { if (Date.now() - ultimaBusqueda < 60_000) no(429, 'tope', 'Ya se preguntó hace menos de un minuto: espera un poco'); ultimaBusqueda = Date.now(); return (descubiertas = { ...camarasVistas(), cuando: new Date().toISOString() }); },
    probarCamara: ({ b }) => { // como el núcleo: solo IP de la casa; la contraseña no se guarda ni vuelve
      if (!/^(192\.0\.2\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(b.ip)) no(400, 'ip_fuera', `${b.ip} no es una dirección de la casa`);
      if (b.contrasena === 'mala') return { ok: false, motivo: 'La cámara no aceptó el usuario o la contraseña', ...SIN_PRUEBA, codec: null, basica: false, textos: { motivo: { clave: 'camara.prueba.credencial', datos: {} } } };
      if (b.contrasena === 'solo-basic') return { ok: false, motivo: 'La cámara solo acepta la contraseña sin cifrar (Basic por http): no se le mandó', ...SIN_PRUEBA, codec: null, basica: false, textos: { motivo: { clave: 'camara.prueba.basic_sin_cifrar', datos: {} } } }; // 1.16: no se intenta
      if (b.tipo === 'rtsp') return { ok: true, motivo: null, ...SIN_PRUEBA, codec: 'H264', basica: true }; // la de ejemplo pide Basic
      return { ...ejemplo('probarCamara'), elegido: b.perfil ?? 'perfil_2' };
    },
    switches: () => [{ clave: 'switch', principal: true, equipo: e.equipos.find((x) => x.tipo === 'switch')?.id ?? null, nombre: 'Switch', fuente: 'switch', escribe: true, puertos: e.puertos.length, leido: D.hace(0) }, ...(switches ? [{ clave: 'sotano', principal: false, equipo: null, nombre: 'sotano', fuente: 'sw-sotano', escribe: !sotanoLee, puertos: sotano.length, leido: D.hace(0) }] : [])],
    puerto: ({ p }) => { const x = e.puertos.find((y) => y.puerto === decodeURIComponent(p.puerto)) ?? no(404, 'no_existe', 'Ese puerto no existe'); return { puerto: x, serie: [D.serie(`sw.${x.puerto}.entrada`, 'bit/s', 24, x.entradaBps / 2, x.entradaBps / 4), D.serie(`sw.${x.puerto}.salida`, 'bit/s', 24, x.salidaBps / 2, x.salidaBps / 4)] }; },
    eventosRed: ({ q }) => { const o = q.get('objeto'), macs = o ? [o, ...(e.equipos.find((x) => x.id === o)?.interfaces.map((i) => i.mac) ?? [])] : null, l = D.eventosRed.filter((x) => !macs || macs.includes(x.objeto)), d = Number(q.get('cursor') ?? 0), n = Number(q.get('limite') ?? 100); return { datos: l.slice(d, d + n), siguiente: d + n < l.length ? String(d + n) : null }; },
    expedienteMac: ({ p: { mac } }) => { const p = { mac: decodeURIComponent(mac) }; const t = tplinkSim && TPLINK.find((y) => y.mac === p.mac); if (t) { const { equipo: _e, ...x } = H.expediente({ p: { equipo: D.uid(16) }, q: new URLSearchParams() }); return { ...x, mac: p.mac, porAp: { 'TP-Link': x.minutos }, porBanda: t.banda ? { [t.banda]: x.minutos } : {}, senal: null }; } /* 1.19: su historia ya va en las series */ if (!conocidas().has(p.mac)) no(404, 'no_existe', 'Eso nunca se ha visto en la red'); const { equipo: _e, ...x } = H.expediente({ p: { equipo: D.uid(16) }, q: new URLSearchParams() }); return { ...x, mac: p.mac }; },
    direcciones: () => ({ red: '192.0.2.0/24', dhcpDesde: '192.0.2.101', direcciones: D.direcciones }),
    buscar: ({ q }) => { const t = (q.get('q') ?? '').toLowerCase(); return e.equipos.filter((x) => `${x.nombre} ${x.interfaces.map((i) => `${i.ip} ${i.mac}`).join(' ')}`.toLowerCase().includes(t)).slice(0, 8).map((x) => ({ tipo: x.interfaces[0]?.donde?.startsWith('AP') ? 'wifi' : 'cable', equipo: x.id, nombre: x.nombre, mac: x.interfaces[0]?.mac ?? '', ip: x.interfaces[0]?.ip ?? null, donde: x.interfaces[0]?.donde ?? '', vista: x.interfaces[0]?.vista ?? null })); },
    listarEquipos: ({ q, ses }) => sinFicha(ses)( ({ datos: e.equipos.filter((x) => (q.get('etapa') ? x.etapa === q.get('etapa') : x.etapa !== 'retirado') && (!q.get('tipo') || x.tipo === q.get('tipo'))), siguiente: null })),
    crearEquipo: ({ b }) => { revisar(b); const { macs = [], ...r } = b; const x = { ...base(r), id: randomUUID(), interfaces: macs.map((m) => { const a = e.porAprobar.find((y) => y.mac === m); return { id: randomUUID(), mac: m, macPrivada: a?.macPrivada ?? false, fabricante: a?.fabricante ?? '', ip: a?.ip ?? null, modoIp: 'dhcp', ipEsperada: null, vista: a?.ultima ?? null, donde: a?.donde ?? null }; }) }; e.equipos.push(x); e.porAprobar = e.porAprobar.filter((y) => !macs.includes(y.mac)); emitir('inventario', { objeto: 'equipo', id: x.id, revision: 1 }); return x; },
    porAprobar: () => e.porAprobar, aprobar: ({ b }) => { e.porAprobar = e.porAprobar.filter((x) => !b.macs.includes(x.mac)); },
    planReemplazo: ({ q }) => ({ nombre: eq(q.get('viejo')).nombre, hereda: ['nombre', 'lugar', 'vigilancia', 'enlaces del diagrama', 'notas'], pasos: [`Reserva la IP para ${q.get('mac')} en el módem`, 'Si es cámara, escribe su contraseña una vez', 'Desconecta el equipo viejo'] }),
    reemplazar: ({ b }) => { const v = eq(b.viejo); v.etapa = 'retirado'; const x = { ...structuredClone(v), id: randomUUID(), etapa: 'en_uso', reemplazaA: v.id, revision: 1 }; x.interfaces = [{ ...x.interfaces[0], id: randomUUID(), mac: b.mac }]; e.equipos.push(x); return x; },
    catalogos: () => ({ tipos: TIPOS, iconos: TIPOS }),
    guias: () => [{ equipo: 'AP', pasos: ['Revisa que el puerto entregue PoE', 'Reinicia el PoE desde su puerto', 'Si no vuelve en 5 minutos, cambia el cable'] }, { equipo: 'Cámara', pasos: ['Mira si contesta el ping', 'Revisa su corriente', 'Quita y pon su flujo en Cámaras'] }, { equipo: 'Módem', pasos: ['Espera 3 minutos', 'Apágalo 30 segundos', 'Llama al proveedor con el reporte de Proveedor'] }],
    bambu: () => ({ equipo: D.uid(11), enLinea: true, estado: 'imprimiendo', avance: 64, capa: 188, capas: 294, restanteS: 4980, termina: D.hace(-83), tarea: 'Soporte de pared', portada: null, camara: null, boquilla: { actual: 219, objetivo: 220 }, cama: { actual: 60, objetivo: 60 }, luz: true, ams: [{ bandeja: 1, material: 'PLA', color: '#E8E2D4', activa: true }, { bandeja: 2, material: 'PLA', color: '#1B1B1E', activa: false }, { bandeja: 3, material: 'PETG', color: '#B88A2B', activa: false }, { bandeja: 4, material: 'TPU', color: '#6E6A62', activa: false }], humedadAms: 3, errores: [], leido: D.hace(0) }),
    impresora: () => ({ equipo: D.uid(10), estado: 'lista', enLinea: true, tintas: [{ color: 'Negro', porcentaje: 72 }, { color: 'Cian', porcentaje: 54 }, { color: 'Magenta', porcentaje: 61 }, { color: 'Amarillo', porcentaje: 23 }] }),
    computadoras: () => [{ equipo: D.uid(8), cpu: 18, ram: 46, disco: 61, discos: [{ nombre: 'C:', pct: 61 }, { nombre: 'E:', pct: null }], encendidoH: 31.5, ssh: true, leido: new Date(Date.now() - 6e4).toISOString() }], // con la hora de ahora: D.hace cuenta desde que arrancó el proceso y en una corrida larga envejece
    routerTplink: () => ({ equipo: D.uid(21), clientes: 3, enLinea: true }),
    equipo: ({ p, ses }) => sinFicha(ses)(eq(p.equipo)),
    editarEquipo: ({ p, b, pin }) => { const x = eq(p.equipo);
      if (pin === '8888') no(423, 'bloqueado', 'PIN bloqueado 15 minutos'); if (pin === '9999') no(403, 'pin', 'Ese PIN no es');
      // 1.16: cambiar IP, MAC o flujo sin PIN deja la contraseña de video en «falta»
      const toca = (b.cambios?.flujos || (b.cambios?.interfaces && JSON.stringify(b.cambios.interfaces.map((i) => [i.mac, i.ipEsperada])) !== JSON.stringify(x.interfaces.map((i) => [i.mac, i.ipEsperada])))) && !pin;
      if (toca && b.revision === x.revision) for (const f of [...(b.cambios.flujos ?? []), ...(x.flujos ?? [])]) f.secreto = 'falta'; if (b.revision !== x.revision) no(409, 'conflicto', 'Alguien lo cambió antes', { actual: x }); revisar(b.cambios ?? {}); const { macs: _m, interfaces, ...c } = b.cambios ?? {}; if (interfaces) c.interfaces = interfaces.map((n) => { const v = x.interfaces.find((y) => y.mac === n.mac); return v ? { ...v, ...n } : { id: randomUUID(), macPrivada: false, fabricante: '', ip: null, modoIp: 'dhcp', ipEsperada: null, vista: null, donde: null, ...n }; }); e.revisiones.unshift({ id: randomUUID(), cuando: new Date().toISOString(), quien: 'admin', objeto: 'equipo', objetoId: x.id, resumen: 'Editó el equipo', antes: { nombre: x.nombre }, despues: { nombre: c.nombre ?? x.nombre }, deshecha: false }); if ('garantia' in c) c.garantiaDias = c.garantia ? Math.round((Date.parse(c.garantia) - Date.parse(new Date().toISOString().slice(0, 10))) / 864e5) : null; return tocar(x, c); },
    borrarEquipo: ({ p, q }) => { if (q.get('confirmo') !== eq(p.equipo).nombre) no(409, 'confirmo', 'El nombre no coincide'); e.equipos = e.equipos.filter((x) => x.id !== p.equipo); },
    retirarEquipo: ({ p }) => tocar(eq(p.equipo), { etapa: 'retirado' }), reactivarEquipo: ({ p }) => tocar(eq(p.equipo), { etapa: 'en_uso' }), moverEquipo: ({ p, b }) => tocar(eq(p.equipo), { lugar: b }), quitarLugar: ({ p }) => tocar(eq(p.equipo), { lugar: null }), ponerSecreto: () => undefined,
    expediente: ({ p, q }) => eq(p.equipo).nombre === 'Cámara anterior' ? { equipo: p.equipo, dias: Number(q.get('dias') ?? 7), primera: null, ultima: null, minutos: 0, porAp: {}, porBanda: {}, ssids: [], senal: null, porHora: Array(24).fill(0), saltos: 0, salidas: 0, ips: [], puertos: [] } : ({ equipo: eq(p.equipo).id, dias: Number(q.get('dias') ?? 7), primera: D.hace(60 * 24 * 60), ultima: D.hace(1), minutos: 8120, porAp: { 'AP Norte': 5200, 'AP Centro': 2400, 'AP Sur': 520 }, porBanda: { '5 GHz': 7100, '2.4 GHz': 1020 }, ssids: ['RedEjemplo'], senal: { min: -78, prom: -57, max: -42 }, porHora: Array.from({ length: 24 }, (_, i) => Math.round(30 + 28 * Math.sin((i - 7) / 3.8))), saltos: 31, salidas: 9, ips: [eq(p.equipo).interfaces[0]?.ip ?? '192.0.2.99'], puertos: [] }),
    revisiones: ({ p }) => ({ datos: e.revisiones.filter((r) => r.objetoId === p.equipo), siguiente: null }),
    deshacer: ({ p }) => Object.assign(e.revisiones.find((r) => r.id === p.revision) ?? no(404, 'no_existe', 'No existe'), { deshecha: true }),
    listarCamaras: () => D.camaras, flujoCamara: ({ p }) => (D.camaras.some((c) => c.id === decodeURIComponent(p.camara)) || no(404, 'no_existe', 'Esa cámara no existe')) && ({ webrtc: '/video/ws?src=ej&clave=k1', mse: '/video/mse?src=ej&clave=k1', clave: 'k1', expira: new Date(Date.now() + 60000).toISOString() }),
    salud: () => [...D.salud, ...(conectorCerca ? [{ nivel: 'revisar', regla: 'conector_cerca_tope', objeto: 'tplink', equipo: null, que: 'La entrega más grande de «tplink» fue de 700 KB: más de la mitad de su tope (1024 KB)', revisar: 'Subir su lecturaKb en conectores.yaml antes de que se descarte una lectura', textos: { que: { clave: 'hallazgo.conector_cerca_tope.que', datos: { conector: 'tplink', kb: 700, tope: 1024 } }, revisar: { clave: 'hallazgo.conector_cerca_tope.revisar', datos: {} } } }] : []), ...(tplinkFuente === 'rechazo' ? [{ nivel: 'problema', regla: 'tplink_rechazo', objeto: 'TP-Link', equipo: null, que: 'El TP-Link rechazó la entrada (la contraseña o el protocolo)', revisar: 'TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; si están bien, el aparato pide otro protocolo y hay que reportarlo. Tonatiuh no vuelve a intentar hasta que cambien los secretos', textos: { que: { clave: 'hallazgo.tplink_rechazo.que', datos: {} }, revisar: { clave: 'hallazgo.tplink_rechazo.revisar', datos: {} } } }] : [])], incidentes: () => D.incidentes,
    foto: ({ q, ses }) => { const t = new Date(q.get('cuando')).getTime(), k = Math.abs(Math.round((D.AHORA - t) / 6e5)); return { cuando: new Date(t).toISOString(), cuandoWifi: new Date(t - 20000).toISOString(), clientes: sinIpPared(D.clientes.filter((_, i) => (i * 7 + k) % 5 !== 0).map((c, i) => ({ ...c, rssi: c.rssi === null ? null : c.rssi - ((i + k) % 6) })), ses), puertos: e.puertos.map((x, i) => ({ puerto: x.puerto, descripcion: x.descripcion, estado: (i + k) % 13 === 6 ? 'abajo' : x.estado, mbps: x.mbps, entradaBps: Math.round((x.entradaBps ?? 0) * (0.3 + ((k + i) % 7) / 6)), salidaBps: Math.round((x.salidaBps ?? 0) * (0.3 + ((k + i) % 5) / 5)) })), anillos: D.anillos }; },
    estadisticas: ({ q }) => Array.from({ length: Number(q.get('dias') ?? 14) }, (_, i) => ({ fecha: new Date(D.AHORA - i * 864e5).toISOString().slice(0, 10), maxClientes: 14 + (i * 5) % 7, horaMax: `${19 + (i % 4)}:10`, nuevos: i % 4 ? 0 : 1, saltos: 40 + (i * 11) % 30, caidasPuertos: i % 5 ? 0 : 2, topPuertos: [{ puerto: 'Gi0/1', bytes: 41e9 + i * 1e9 }, { puerto: 'Gi0/6', bytes: 18e9 }, { puerto: 'Gi0/10', bytes: 11e9 }], presenciaMin: { 'Teléfono A': 900 - i * 13, 'Teléfono B': 640 + i * 9 } })),
    clavesMetricas: () => ['net.latencia', 'net.bajada', 'sw.temperatura', 'sw.cpu', ...D.listaAps.flatMap((a) => [`ap.${a.nombre}.clientes`, `ap.${a.nombre}.2.4.uso_canal`, `ap.${a.nombre}.5.uso_canal`]), ...D.puertos.map((p) => `sw.${p.puerto}.descartes`), ...D.clientes.map((c) => `wifi.${c.mac}.rssi`), 'host.temperatura', 'host.bajo_voltaje', `pc.${D.uid(8)}.cpu`, `pc.${D.uid(8)}.ram`],
    metrica: ({ p, q }) => { const k = decodeURIComponent(p.clave), senal = /^wifi\.(.+)\.rssi$/.exec(k)?.[1]; if (senal && !D.clientes.some((c) => c.mac === senal && c.rssi !== null)) return { clave: k, unidad: 'dBm', porHora: Number(q.get('horas') ?? 24) > 24, puntos: [] }; const [u, b, a] = { 'net.latencia': ['ms', 13, 3], 'net.bajada': ['Mb/s', 90, 8], 'sw.temperatura': ['°C', 48, 2], 'sw.cpu': ['%', 12, 5], 'host.temperatura': ['°C', 55, 4], [`pc.${D.uid(8)}.cpu`]: ['%', 24, 14], [`pc.${D.uid(8)}.ram`]: ['%', 46, 7] }[k] ?? (/^ap\..*clientes$/.test(k) ? ['clientes', 5, 2] : /uso_canal$/.test(k) ? ['%', 30, 12] : /descartes$/.test(k) ? ['paquetes/h', 40, 30] : /^wifi\..*rssi$/.test(k) ? ['dBm', -58, 8] : /bajo_voltaje$/.test(k) ? ['0/1', 0, 0] : no(404, 'no_existe', 'Esa métrica no existe')); return D.serie(k, u, Number(q.get('horas') ?? 24), b, a, k === 'net.latencia' ? 6 : 0); },
    internet: () => D.internet, proveedor: () => ({ nombre: 'Internet de Ejemplo', dias: D.dias, meses: D.meses }),
    primerArranque: () => ({ pendiente: arranque.pendiente, huellaCA: ejemplo('primerArranque').huellaCA }),
    reclamarPrimerArranque: ({ b }) => {
      if (!arranque.pendiente) no(404, 'hecho', 'El primer arranque ya se hizo', undefined, { mensaje: { clave: 'error.primer_arranque.hecho', datos: {} } });
      if (arranque.fallas >= 5) no(429, 'tope', 'Demasiados intentos: espera 900 s', undefined, { mensaje: { clave: 'error.primer_arranque.tope', datos: { segundos: 900 } } });
      if (b.codigo.toUpperCase() !== 'ABCD2345') { arranque.fallas++; no(401, 'codigo', 'Ese código no es', undefined, { mensaje: { clave: 'error.primer_arranque.codigo', datos: {} } }); }
      arranque.ficha = randomBytes(24).toString('hex'); return { ficha: arranque.ficha, vence: new Date(Date.now() + 18e5).toISOString() };
    },
    terminarPrimerArranque: ({ b }) => { if (!arranque.pendiente || b.ficha !== arranque.ficha) no(401, 'ficha', 'La ficha no vale o venció: vuelve a escribir el código', undefined, { mensaje: { clave: 'error.primer_arranque.ficha', datos: {} } }); arranque.pendiente = false; },
    observados: () => [...e.equipos.filter((x) => x.etapa === 'en_uso').flatMap((x) => x.interfaces.map((i) => ({ ip: i.ip, mac: i.mac, fabricante: i.fabricante || null, nombreSugerido: x.nombre, vistoUltimo: i.vista ?? D.hace(0), conectado: x.estado !== 'caido', enInventario: true }))), ...e.porAprobar.map((x) => ({ ip: x.ip, mac: x.mac, fabricante: x.fabricante || null, nombreSugerido: x.fabricante ? `Equipo de ${x.fabricante}` : null, vistoUltimo: x.ultima, conectado: true, enInventario: false }))],
    aprobarTodos: () => { const l = e.porAprobar; for (const x of l) H.crearEquipo({ b: { nombre: x.fabricante ? `Equipo de ${x.fabricante}` : x.mac, tipo: 'otro', macs: [x.mac] } }); return { aprobados: l.length }; },
    energia: () => ({ watts: 38.6, kwhMes: 27.8, horas: 215, huecos: [{ desde: D.hace(60 * 24 * 9), hasta: D.hace(60 * 24 * 8.5) }], puertos: e.puertos.filter((x) => x.poe?.watts).map((x) => ({ puerto: x.puerto, descripcion: x.descripcion, watts: x.poe.watts, kwhMes: Math.round(x.poe.watts * 7.2) / 10 })) }),
    importarPisos: ({ b }) => {
      const ext = b.flatMap((p) => p.cuartos.flatMap((c) => c.puntos ?? [[c.x + c.ancho, c.y + c.fondo]])), terreno = [Math.max(100, ...ext.map((q) => q[0])), Math.max(100, ...ext.map((q) => q[1]))];
      ponerMaqueta({ terreno, pisos: b.map((p) => ({ id: p.id, titulo: p.titulo, cuartos: p.cuartos.map((c) => ({ nombre: c.nombre, tipo: 'cuarto', abierto: false, poligono: c.puntos ?? [[c.x, c.y], [c.x + c.ancho, c.y], [c.x + c.ancho, c.y + c.fondo], [c.x, c.y + c.fondo]], estilo: null, nota: null, etiqueta: null, acostado: null })), escalera: null, entrada: null })) });
      return H.casaPisos();
    },
    crearPiso: ({ b }) => {
      const l = casa.maqueta.pisos;
      if (l.length >= 8) no(409, 'pisos_tope', 'Hasta 8 pisos');
      let n = l.length; while (l.some((x) => x.id === `p${n}`)) n++;
      const id = `p${n}`, nuevo = { id, titulo: b.titulo, cuartos: [], escalera: null, entrada: null };
      medidas.set(id, [b.anchoCm, b.fondoCm]);
      ponerMaqueta(conTerreno([...l.slice(0, b.orden ?? l.length), nuevo, ...l.slice(b.orden ?? l.length)]));
      return H.casaPisos().find((x) => x.id === id);
    },
    editarPiso: ({ p, b }) => {
      const l = casa.maqueta.pisos.filter((x) => x.id !== p.piso), este = casa.maqueta.pisos.find((x) => x.id === p.piso) ?? no(404, 'no_existe', 'Ese piso no existe', undefined, { mensaje: { clave: 'error.plano.piso', datos: {} } });
      medidas.set(p.piso, [b.anchoCm, b.fondoCm]);
      const i = b.orden ?? casa.maqueta.pisos.indexOf(este);
      ponerMaqueta(conTerreno([...l.slice(0, i), { ...este, titulo: b.titulo }, ...l.slice(i)]));
      return H.casaPisos().find((x) => x.id === p.piso);
    },
    quitarPiso: ({ p }) => {
      if (!casa.maqueta.pisos.some((x) => x.id === p.piso)) no(404, 'no_existe', 'Ese piso no existe', undefined, { mensaje: { clave: 'error.plano.piso', datos: {} } });
      medidas.delete(p.piso);
      ponerMaqueta(conTerreno(casa.maqueta.pisos.filter((x) => x.id !== p.piso)));
      for (const x of e.equipos) if (x.lugar?.piso === p.piso) x.lugar = null;
    },
    quitarFondoPiso: ({ p }) => { if (!fondos.delete(p.piso)) no(404, 'no_existe', 'Ese piso no tiene fondo'); },
    tiposConector: () => TIPOS_CON,
    bloquesConector: () => [...bloques.values()],
    ponerBloqueConector: ({ p, b, ses }) => {
      const t = revisaBloque(p.conector, b), antes = bloques.get(t.id), ahora = new Date().toISOString();
      const secretos = Object.fromEntries(t.secretos.map((x) => [x.nombre, b.secretos && x.nombre in b.secretos ? b.secretos[x.nombre] !== null : !!antes?.secretos[x.nombre]]));
      const x = { id: t.id, campos: b.campos, secretos, cambiado: ahora, quien: ses.usuario ?? 'admin', rearme: { estado: 'pendiente', cambiado: ahora, armado: antes?.rearme.armado ?? null, error: null } };
      bloques.set(t.id, x);
      setTimeout(() => { if (bloques.get(t.id) === x) x.rearme = { ...x.rearme, estado: 'al_dia', armado: new Date().toISOString() }; }, 300).unref();
      return x;
    },
    quitarBloqueConector: ({ p }) => { if (!bloques.delete(p.conector)) no(404, 'no_existe', 'Ese conector no tiene bloque'); },
    probarConector: async ({ p, b }) => {
      const t = revisaBloque(p.conector, b), antes = bloques.get(t.id);
      // Como el núcleo (auditoría 0.2): con otro destino, los secretos guardados no se usan.
      const destino = (c) => JSON.stringify(t.campos.filter((x) => ['ip', 'url', 'direccion', 'lista'].includes(x.tipo)).map((x) => c?.[x.nombre] ?? null));
      if (antes && t.secretos.length && destino(antes.campos) !== destino(b.campos) && !Object.keys(b.secretos ?? {}).length) { const l = t.secretos.map((x) => x.nombre).join(', '); no(400, 'otro_destino', `Con otro destino, escribe sus secretos para probar (${l}): los guardados solo van adonde ya iban`, { secretos: l }, { mensaje: { clave: 'error.conector.otro_destino', datos: { secretos: l } } }); }
      if (probando) no(429, 'prueba_ocupada', 'Ya hay una prueba en curso: espera a que termine', undefined, { mensaje: { clave: 'error.conector.prueba_ocupada', datos: {} } });
      probando = true;
      try { await new Promise((ok) => setTimeout(ok, duraPrueba).unref()); } finally { probando = false; }
      const mal = pruebaMal ?? (JSON.stringify(b.campos).includes('192.0.2.250') ? 'No contestó en 5 s' : null);
      return mal ? { ok: false, duracionMs: duraPrueba, leido: [], error: mal } : { ok: true, duracionMs: duraPrueba, leido: t.fuentes.map((f, i) => ({ fuente: f, conteo: [16, 4, 12][i % 3], version: i ? null : 'EJ 1.2' })), error: null };
    },
    saludHost: () => (host.esRaspberry ? { esRaspberry: true, temperatura: 54.2, bajoVoltajeAhora: false, bajoVoltajeDesdeArranque: false, frenadaAhora: false, frenadaDesdeArranque: false, discoPct: 38, discoLibreGb: 17.4, ramPct: 41, carga: 0.62, encendidoH: 612, ...host } : { esRaspberry: false, temperatura: null, discoPct: 38, discoLibreGb: 17.4, ramPct: 41, carga: 0.62, encendidoH: 612, ...host }),
    syslog: ({ q }) => ({ datos: [['switch', 5, '%LINK-3-UPDOWN', 'Interface GigabitEthernet0/7, changed state to up', 92], ['switch', 3, '%LINK-3-UPDOWN', 'Interface GigabitEthernet0/7, changed state to down', 94], ['wifi', 6, '%CLIENT-6-JOIN', 'Cliente 00:00:5e:00:53:16 entró en AP Sur', 3], ['wifi', 4, '%RADIO-4-POWER', 'AP Azotea bajó potencia en 5 GHz', 220], ['switch', 6, '%SYS-6-CONFIG_I', 'Configured from console by admin on vty0', 1400]].map(([emisor, severidad, codigo, texto, m]) => ({ cuando: D.hace(m), emisor, severidad, codigo, texto })).filter((x) => (!q.get('emisor') || x.emisor === q.get('emisor')) && (!q.get('severidad') || x.severidad <= Number(q.get('severidad')))), siguiente: null }),
    configCambios: () => [{ cuando: D.hace(1400), emisor: 'switch', quien: 'admin', desde: '192.0.2.60', texto: 'Configuró desde vty0' }, { cuando: D.hace(9000), emisor: 'wifi', quien: 'admin', desde: '192.0.2.60', texto: 'Cambió el canal de AP Norte' }],
    bitacora: () => ({ datos: D.bitacora, siguiente: null }), verificarBitacora: () => ({ integra: true, renglones: 412, primeraFalla: null, verificada: D.hace(600) }),
    listarRespaldos: () => [...e.respaldos, ...(switches ? [{ equipo: 'sotano', nombre: 'Switch sotano', automatico: true, arranque: true, respaldos: [{ id: '20261129-120500', tipo: 'texto', bytes: 2210, tomado: D.hace(9), origen: 'semanal' }], textos: { nombre: { clave: 'respaldo.equipo.otro_switch', datos: { nombre: 'sotano' } } } }] : [])],
    // Plantillas: como plantillas.yaml y el plan del núcleo, con datos sintéticos.
    plantillasPuerto: ({ p }) => { const x = puertoDe(p.puerto), no = prohibido(x); return { plantillas: ['ap', 'pc'].map((id) => ({ id, nombre: id === 'ap' ? 'Para AP' : 'Para PC', campos: [{ id: 'descripcion', tipo: 'cadena', hoy: x.descripcion || null, maximo: 64, patron: '^[!-~]([ -~]*[!-~])?$' }, ...(id === 'pc' ? [{ id: 'vlan', tipo: 'vlan', hoy: x.vlan === null ? null : String(x.vlan), opciones: D.sw().vlans }] : [])], motivoNo: no, textos: { nombre: { clave: `plantilla.${id}.nombre`, datos: {} }, ...(no ? { motivoNo: { clave: 'planpuerto.motivo.prohibido', datos: {} } } : {}) } })), ultima: [...planes.values()].filter((y) => y.puerto === x.puerto).at(-1) ?? null }; },
    simulacro: async ({ p, q, ses }) => {
      const x = puertoDe(p.puerto), id = q.get('plantilla');
      if (prohibido(x)) no(403, 'plan', `En ${x.puerto} no se aplican plantillas`);
      if (x.raro) no(403, 'no_reconozco', `Puerto con configuración que no reconozco: ${x.raro}`);
      if (q.get('leer') === 'true') { if (ses?.rol !== 'admin') no(403, 'sin_permiso', 'Leer el equipo es solo de quien administra'); await tarea('leer_config', 'switch', 'Switch 3560-CX', ses.usuario, () => ({}), () => ({ texto: 'configuración leída', clave: 'tarea.leida' })); }
      return simula(x, id, q.get('descripcion') ?? x.descripcion, Number(q.get('vlan') ?? x.vlan ?? 1), q.get('leer') === 'true');
    },
    aplicarPlan: ({ p, q, b, ses }) => {
      const x = puertoDe(p.puerto), s = simula(x, b.plantilla, b.descripcion ?? x.descripcion, b.vlan ?? x.vlan ?? 1, true);
      if (prohibido(x)) no(403, 'plan', `En ${x.puerto} no se aplican plantillas`);
      if ([...planes.values()].some((z) => z.puerto === x.puerto && !z.cerrado && z.puede.some((k) => k === 'deshacer' || k === 'regresar'))) no(409, 'sin_cerrar', `${x.puerto} tiene un plan sin cerrar: deshazlo, regrésalo o dalo por bueno`);
      if (sinVivo) no(409, 'sin_config', 'Para aplicar hace falta el simulacro con la configuración leída ahora');
      if (b.huella !== s.huella) no(409, 'cambio', 'El puerto ya no está como en el simulacro: vuelve a hacerlo');
      if (s.corta && !b.confirmado) no(428, 'falta_confirmar', 'Puede cortarle la energía a lo que está conectado');
      const y = { id: randomUUID(), ...(q.get('switch') ? { switch: q.get('switch') } : {}), puerto: x.puerto, plantilla: b.plantilla, fase: 'en_curso', paso: 'aplicando', renglon: null, renglones: s.renglones.map(({ estado, motivo: _m, ...r }) => ({ ...r, resultado: estado === 'ya_esta' ? 'quedo' : 'pendiente', leido: null, cuando: null })), copiar: s.copiar, inverso: s.inverso, vecino: s.vecino, detalle: '', inicio: new Date().toISOString(), fin: null, duraS: 120, quien: ses.usuario, puede: [], noPuede: [] };
      const hace = y.renglones.filter((r) => r.hace === 'tonatiuh' && r.id !== 'prender' && r.resultado === 'pendiente');
      if (s.renglones.every((r) => r.estado === 'ya_esta')) no(409, 'nada', 'No hay nada que aplicar: ya está todo');
      return corre(y, [...hace.map((r) => ['aplicando', r.id, () => { if (planMal) { r.resultado = 'no_quedo'; r.leido = r.antes; return 'mal'; } r.resultado = 'quedo'; r.cuando = new Date().toISOString(); if (r.id === 'descripcion') x.descripcion = b.descripcion; if (r.id === 'vlan') x.vlan = b.vlan; if (r.id === 'poe') x.poe = { ...x.poe, estado: 'apagado', watts: 0 }; }]), ['esperando_vecino', null, () => {}]], () => y.renglones.some((r) => r.resultado === 'pendiente') ? 'listo; falta comprobar lo pegado y prender' : 'quedó como el simulacro');
    },
    planEstado: ({ p }) => planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe'),
    comprobarPlan: async ({ p, ses }) => {
      const y = planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe');
      await tarea('leer_config', 'switch', 'Switch 3560-CX', ses.usuario, () => ({}), () => ({ texto: 'configuración leída', clave: 'tarea.leida' }));
      for (const r of y.renglones) if (r.hace === 'a_mano' && r.resultado !== 'quedo') Object.assign(r, { resultado: pegado.has(r.id) ? 'quedo' : r.id === 'tormenta' ? 'distinto' : r.id === 'modo' ? 'no_se_sabe' : 'falta', leido: r.id === 'tormenta' && !pegado.has(r.id) ? 'storm-control broadcast level 20.00' : null, cuando: new Date().toISOString() });
      y.copiar = bloque(y.puerto, y.renglones.filter((r) => r.hace === 'a_mano' && r.resultado !== 'quedo').map((r) => r.comando));
      ofrece(y); emitir('plan', y); return y;
    },
    prenderPlan: ({ p, b }) => {
      const y = planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe'), r = y.renglones.find((z) => z.id === 'prender');
      if (!y.puede.includes('prender') && !b.deTodosModos) no(409, 'falta_comprobar', 'Falta comprobar lo que se pega, o prender de todos modos');
      return corre(y, [['prendiendo', 'prender', () => { r.resultado = 'quedo'; r.cuando = new Date().toISOString(); puertoDe(y.puerto).estado = 'arriba'; }], ['esperando_enlace', null, () => {}]], () => 'quedó como el simulacro');
    },
    deshacerPlan: ({ p }) => { const y = planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe'); return corre(y, [['deshaciendo', null, () => { for (const r of y.renglones) if (r.hace === 'tonatiuh' && r.resultado === 'quedo' && r.antes !== r.despues) r.resultado = 'se_deshizo'; }]], () => 'se regresó todo', 'deshecha'); },
    regresarPlan: ({ p, b }) => { const y = planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe'); if (!y.puede.includes('regresar')) no(409, 'no_se_puede', 'No quedó nada por regresar'); if (!b.confirmado) no(428, 'falta_confirmar', 'Regresar puede cortar el puerto'); return corre(y, [['deshaciendo', null, () => { for (const r of y.renglones) if (r.hace === 'tonatiuh' && r.cuando) r.resultado = 'se_deshizo'; }]], () => 'se regresó todo', 'deshecha'); },
    darPorBueno: ({ p }) => { const y = planes.get(p.plan) ?? no(404, 'no_existe', 'Ese plan no existe'); if (!y.puede.includes('darPorBueno')) no(409, 'cerrado', 'Ya se dio por bueno'); y.cerrado = new Date().toISOString(); ofrece(y); emitir('plan', y); return y; },
    paneles: ({ ses }) => misPaneles(ses),
    crearPanel: ({ b, ses }) => { const m = misPaneles(ses); if (m.paneles.length >= 12) no(409, 'tope', 'A lo más 12 paneles'); revisaPiezas(b.piezas); const x = { id: randomUUID(), revision: 1, nombre: b.nombre, piezas: b.piezas, escena: b.escena ?? null }; m.paneles.push(x); emitir('inventario', { objeto: 'panel', id: x.id, revision: 1 }); return x; },
    ordenarPaneles: ({ b, ses }) => { const m = misPaneles(ses); if (b.orden.length !== m.paneles.length || !m.paneles.every((p) => b.orden.includes(p.id))) no(400, 'orden', 'El orden debe traer todos tus paneles, cada uno una vez'); m.paneles.sort((x, y) => b.orden.indexOf(x.id) - b.orden.indexOf(y.id)); m.abre = b.abre; emitir('inventario', { objeto: 'panel', id: 'orden', revision: 1 }); return m; },
    guardarPanel: ({ p, b, ses }) => { const x = misPaneles(ses).paneles.find((y) => y.id === p.panel) ?? no(404, 'no_existe', 'Ese panel no existe'); if (b.revision !== x.revision) no(409, 'revision', 'Otra pantalla guardó ese panel: se muestra lo último', { actual: x }); revisaPiezas(b.piezas); Object.assign(x, { nombre: b.nombre, piezas: b.piezas, escena: b.escena ?? null, revision: x.revision + 1 }); emitir('inventario', { objeto: 'panel', id: x.id, revision: x.revision }); return x; },
    borrarPanel: ({ p, ses }) => { const m = misPaneles(ses), i = m.paneles.findIndex((y) => y.id === p.panel); if (i < 0) no(404, 'no_existe', 'Ese panel no existe'); m.paneles.splice(i, 1); if (m.abre === p.panel) m.abre = null; for (const k of paredes) if (k.panel === p.panel) k.panel = null; emitir('inventario', { objeto: 'panel', id: p.panel, revision: 1 }); },
    panelPared: () => ({ panel: structuredClone(misPaneles({ usuario: 'admin' }).paneles.find((x) => x.id === paredes[0]?.panel) ?? null) }),
    ponerPanelPared: ({ p, b, ses }) => { const k = paredes.find((x) => x.id === p.llave) ?? no(404, 'no_existe', 'No existe'); if (b.panel && !misPaneles(ses).paneles.some((x) => x.id === b.panel)) no(404, 'no_existe', 'Ese panel no existe'); k.panel = b.panel; emitir('inventario', { objeto: 'panel', id: b.panel ?? 'pared', revision: 1 }); },
    programadas: () => ({ datos: programadas, zona: ZONA, maximo: 20 }),
    simularProgramada: ({ q }) => { const x = puertoDe(q.get('puerto')); return simulaHora(x, { tipo: q.get('tipo'), fecha: q.get('fecha'), hora: q.get('hora'), dias: q.get('dias')?.split(',') }); },
    programar: ({ b, ses }) => {
      const x = puertoDe(b.puerto), s = simulaHora(x, b.cuando);
      if (s.motivoNo) no(403, 'puerto', s.motivoNo);
      if (!s.siguientes.length) no(400, 'pasada', 'Esa hora ya pasó');
      if (programadas.some((p) => p.activa && p.accion === b.accion && p.puerto === b.puerto && JSON.stringify(p.cuando) === JSON.stringify(b.cuando))) no(409, 'igual', 'Ya hay una igual');
      if (s.aviso && !b.confirmado) no(428, 'falta_confirmar', s.aviso);
      const p = { id: randomUUID(), ...(b.switch ? { switch: b.switch } : {}), accion: b.accion, puerto: b.puerto, valor: b.valor ?? null, cuando: b.cuando, zona: ZONA, quien: ses.usuario, creada: new Date().toISOString(), activa: true, siguiente: s.siguientes[0], cancelada: null, ultima: null, motivoNo: null };
      programadas.unshift(p); emitir('programada', p); return p;
    },
    confirmarProgramada: ({ p, b }) => { // 1.16
      const x = programadas.find((y) => y.id === p.programada) ?? no(404, 'no_existe', 'Ese cambio programado no existe');
      if (!x.porConfirmar) no(409, 'no_por_confirmar', 'Esa programada no está por confirmar');
      if (x.aviso && !b.confirmado) no(428, 'falta_confirmar', x.aviso);
      const s = simulaHora(puertoDe(x.puerto), x.cuando);
      Object.assign(x, { porConfirmar: false, activa: true, siguiente: s.siguientes[0] ?? null }); emitir('programada', x); return x;
    },
    corridasProgramada: ({ p, q }) => { const x = programadas.find((y) => y.id === p.programada) ?? no(404, 'no_existe', 'Ese cambio programado no existe'); const l = x.ultima ? [x.ultima, ...Array.from({ length: 40 }, (_, i) => ({ tocaba: D.hace(60 * 24 * 7 * (i + 2)), cuando: D.hace(60 * 24 * 7 * (i + 2)), resultado: i === 1 ? 'fallo' : 'hecha', accion: null, motivo: i === 1 ? 'El switch no contestó: no se insiste' : 'Se hizo' }))] : [], d = Number(q.get('cursor') ?? 0), n = Number(q.get('limite') ?? 30); return { datos: l.slice(d, d + n), siguiente: d + n < l.length ? String(d + n) : null }; },
    cancelarProgramada: ({ p, ses }) => { const x = programadas.find((y) => y.id === p.programada) ?? no(404, 'no_existe', 'Ese cambio programado no existe'); if (!x.activa) no(409, 'acabada', 'Ya acabó o se canceló'); Object.assign(x, { activa: false, siguiente: null, cancelada: { quien: ses.usuario, cuando: new Date().toISOString() } }); emitir('programada', x); },
    reportes: () => D.reportes(), reporte: ({ p }) => D.reporte(p.mes) ?? no(404, 'no_hay', 'De ese mes no hay datos'), tendencias: () => D.tendencias(),
    // Bloqueos: como el núcleo, lee la lista, niega antes del PIN y solo dice «hecha» si la leyó de vuelta.
    bloqueosWifi: () => ({ estado: bloqueo.estado, motivo: bloqueo.estado === 'listo' ? null : MOTIVO_BLOQUEO[bloqueo.estado][0], faltan: bloqueo.estado === 'no_configurado' ? ['llave', 'huella', 'intocables'] : [], leido: bloqueo.estado === 'no_configurado' || bloqueo.nunca ? null : D.hace(bloqueo.estado === 'listo' ? 0 : 95), bloqueados: bloqueo.estado === 'no_configurado' || bloqueo.nunca ? null : bloqueados, intocables: bloqueo.estado === 'no_configurado' ? null : D.intocables, porHora: { maximo: 5, quedan: bloqueo.quedan, libre: bloqueo.quedan ? null : D.hace(-22) },
      avisos: AVISOS_BLOQUEO.map((x) => x[0]), enCurso: cambiosB.find((x) => x.fase === 'en_curso') ?? null, ultimo: null, textos: { ...(bloqueo.estado === 'listo' ? {} : { motivo: { clave: MOTIVO_BLOQUEO[bloqueo.estado][1], datos: {} } }), ...Object.fromEntries(AVISOS_BLOQUEO.map((x, i) => [`avisos.${i}`, { clave: x[1], datos: x[2] ?? {} }])) } }),
    puedeBloquear: ({ p }) => {
      const m = decodeURIComponent(p.mac), q = macB(m), d = porDondeB(m), l = avisosB(m), n = noB(m);
      return { mac: m, nombre: q.nombre, equipo: q.equipo, macPrivada: q.macPrivada, ...d, bloqueado: bloqueo.estado === 'listo' ? bloqueados.some((x) => x.mac === m) : null, puede: !n, motivoNo: n?.[0] ?? null, avisos: n ? [] : l.map((x) => x[0]), textos: { ...(n ? { motivoNo: { clave: n[1], datos: n[2] ?? {} } } : {}), ...Object.fromEntries(n ? [] : l.map((x, i) => [`avisos.${i}`, { clave: x[1], datos: x[2] ?? {} }])) } };
    },
    cambiarBloqueoWifi: ({ b, ses }) => {
      const m = b.mac, q = b.accion === 'desbloquear' ? { nombre: bloqueados.find((x) => x.mac === m)?.nombre ?? null } : macB(m), n = b.accion === 'bloquear' ? noB(m) : null;
      if (bloqueo.estado === 'no_configurado') no(503, 'no_configurado', 'Bloquear en el Wi-Fi no está configurado en el ejecutor');
      if (n) no(403, 'intocable', n[0]);
      if (bloqueo.nombre || (b.nombre ?? null) !== q.nombre) { const actual = bloqueo.nombre ?? q.nombre; if (actual !== b.nombre) { if (bloqueo.nombre) for (const c of D.clientes) if (c.mac === m) c.nombre = actual; bloqueo.nombre = null; no(409, 'nombre', 'Su nombre ya no es ese: vuelve a mirar a quién es', { actual }); } }
      if (b.accion === 'bloquear' && !b.motivo?.trim()) no(400, 'motivo', 'Motivo: de 1 a 100 caracteres, sin caracteres de control');
      if (!b.confirmado) no(428, 'falta_confirmar', `Confirma que es ${m}: se queda sin este Wi-Fi`, { nombre: q.nombre, mac: m, avisos: avisosB(m).map((x) => x[0]) });
      if (b.accion === 'bloquear' && !bloqueo.quedan) no(429, 'tope', 'A lo más 5 bloqueos por hora; el siguiente, más tarde');
      const x = { id: randomUUID(), accion: b.accion, mac: m, nombre: q.nombre, fase: 'en_curso', paso: 'conectando', quedo: null, sesion: null, detalle: '', inicio: new Date().toISOString(), fin: null, duraS: 20, quien: ses.usuario };
      cambiosB.push(x); emitir('bloqueoWifi', x);
      const copia = structuredClone(x);
      setTimeout(() => { x.paso = 'escribiendo'; emitir('bloqueoWifi', x); }, dura / 2).unref();
      setTimeout(() => {
        const duda = bloqueo.revisar, bloquea = b.accion === 'bloquear';
        if (!duda && bloquea) { bloqueados.unshift({ mac: m, nombre: q.nombre, equipo: q.equipo ?? null, macPrivada: q.macPrivada ?? false, tipo: 'a_mano', marca: 'Tonatiuh-0197a001', quien: ses.usuario, desde: new Date().toISOString(), motivo: b.motivo, puede: true, motivoNo: null }); bloqueo.quedan--; }
        if (!duda && !bloquea) bloqueados.splice(bloqueados.findIndex((y) => y.mac === m), 1);
        const [t, c] = duda ? ['Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista', 'no_se_sabe'] : bloquea ? ['Bloqueado: está en la lista del controlador', 'bloqueado'] : ['Desbloqueado: ya no está en la lista del controlador', 'libre'];
        Object.assign(x, { fase: duda ? 'revisar' : 'hecha', paso: null, quedo: duda ? 'no_se_sabe' : bloquea ? 'bloqueado' : 'libre', sesion: bloquea ? 'se_pidio' : 'no_aplica', detalle: t, fin: new Date().toISOString(), textos: { detalle: { clave: `bloqueo.detalle.${c}`, datos: {} } } });
        emitir('bloqueoWifi', x); emitir('inventario', { objeto: 'bloqueos', id: m, revision: 1 });
      }, dura).unref();
      return copia;
    },
    cambioBloqueoWifi: ({ p }) => cambiosB.find((x) => x.id === p.cambio) ?? no(404, 'no_existe', 'Ese cambio no existe'),
    etiquetas: () => { const m = new Map(); for (const x of e.equipos) if (x.etapa === 'en_uso') for (const t of x.etiquetas ?? []) { const k = t.toLowerCase(), y = m.get(k) ?? { etiqueta: t, equipos: 0 }; y.equipos++; m.set(k, y); } return [...m.values()].sort((a, b) => a.etiqueta.localeCompare(b.etiqueta)); },
    versiones: ({ p, q }) => { eq(p.equipo); const v = D.versiones(p.equipo), d = Number(q?.get('cursor') ?? 0); return { ...v, datos: v.datos.slice(d, d + 50), siguiente: d + 50 < v.datos.length ? String(d + 50) : null }; },
    auditoria: () => auditorias,
    silenciarHallazgo: ({ p, b, ses }) => { const h = auditorias[0].hallazgos.find((x) => x.id === p.hallazgo) ?? no(404, 'no_existe', 'Ese hallazgo no existe'); h.silenciado = { motivo: b.motivo, quien: ses.usuario, cuando: new Date().toISOString() }; emitir('inventario', { objeto: 'auditoria', id: p.equipo, revision: 1 }); },
    oirHallazgo: ({ p }) => { const h = auditorias[0].hallazgos.find((x) => x.id === p.hallazgo) ?? no(404, 'no_existe', 'Ese hallazgo no existe'); h.silenciado = null; emitir('inventario', { objeto: 'auditoria', id: p.equipo, revision: 1 }); },
    lineaTiempo: ({ q }) => {
      const todo = D.linea().filter((c) => ['equipo', 'quien', 'tipo'].every((k) => !q.get(k) || c[k] === q.get(k)) && (!q.get('desde') || (c.hasta ?? c.cuando) >= q.get('desde')) && (!q.get('hasta') || c.cuando <= q.get('hasta')) && (!q.get('q') || JSON.stringify(c).toLowerCase().includes(q.get('q').toLowerCase())));
      const d = Number(q.get('cursor') ?? 0), n = Number(q.get('limite') ?? 100);
      return { datos: todo.slice(d, d + n), siguiente: d + n < todo.length ? String(d + n) : null, comparableDesde: D.hace(60 * 24 * 180), opciones: { equipos: ['switch', 'ewc'], quienes: ['admin', 'operador'], tipos: ['accion', 'plan', 'sesion', 'renglones', 'guardado', 'inventario', 'efecto', 'version'] } };
    },
    luzBambu: async ({ b, ses }) => { await tarea('luz', D.uid(11), eq(D.uid(11)).nombre, ses.usuario, () => ({}), () => ({ texto: b.encendida ? 'encendida' : 'apagada', clave: b.encendida ? 'tarea.luz.encendida' : 'tarea.luz.apagada' })); },
    tomarRespaldo: ({ p, ses }) => { const r = e.respaldos.find((x) => x.equipo === p.equipo) ?? no(404, 'no_existe', 'No existe'); return tarea('respaldo', p.equipo, r.nombre, ses.usuario, () => { const nuevo = { id: '20261129-180000', tipo: 'texto', bytes: 6411, tomado: D.hace(0), origen: 'boton' }; D.CONFIGS['20261129-180000'] = D.CONFIGS.ahora; if (!r.respaldos.some((x) => x.id === nuevo.id)) { r.respaldos.unshift(nuevo); return { respaldo: nuevo, nuevo: true }; } return { respaldo: r.respaldos[0], nuevo: false }; }, (x) => ({ texto: `${x.nuevo ? 'guardado' : 'sin cambios desde'} ${x.respaldo.id}`, clave: x.nuevo ? 'tarea.respaldo.guardado' : 'tarea.respaldo.sin_cambios', datos: { respaldo: x.respaldo.id } })); },
    subirRespaldo: ({ p, b }) => { const x = { id: '20261129-180100', tipo: 'texto', bytes: Math.round(b.base64.length * 0.75), tomado: D.hace(0), origen: 'subido' }; e.respaldos.find((r) => r.equipo === p.equipo)?.respaldos.unshift(x); return x; },
    compararRespaldos: ({ p, q, ses }) => [q.get('a'), q.get('b')].some((x) => x === 'ahora' || x === 'arranque') && ses?.rol !== 'admin' ? no(403, 'sin_permiso', 'Pedirle la configuración al equipo es solo de quien administra') : [q.get('a'), q.get('b')].includes('ahora') ? tarea('leer_config', p.equipo, e.respaldos.find((x) => x.equipo === p.equipo)?.nombre ?? p.equipo, ses.usuario, () => diferencias(q.get('a'), q.get('b'), config(q.get('a')), config(q.get('b'))), () => ({ texto: 'configuración leída', clave: 'tarea.leida' })) : diferencias(q.get('a'), q.get('b'), config(q.get('a')), config(q.get('b'))),
    compararPuertos: ({ q }) => { const c = config(q.get('respaldo')), uno = (p) => { const i = c.indexOf(`interface GigabitEthernet${p.slice(2)}`), f = c.indexOf('!', i); return i < 0 ? [] : c.slice(i, f); }; return diferencias(q.get('a'), q.get('b'), uno(q.get('a')), uno(q.get('b'))); },
    verRespaldo: ({ p }) => ({ texto: config(p.respaldo).join('\n') }), borrarRespaldo: ({ p }) => { const r = e.respaldos.find((x) => x.equipo === p.equipo); r.respaldos = r.respaldos.filter((x) => x.id !== p.respaldo); },
    accionesDisponibles: () => { // como Disponibles() del ejecutor: todas, cada una una vez
      const porque = (x, a) => x.protegido?.bloquea.includes(a) ? ['protegido', `Protegido: ${x.protegido.aviso}`, { aviso: x.protegido.aviso }] : a.startsWith('poe_') && !x.poe ? ['sin_poe', 'Este puerto no da energía'] : a === 'vlan' && x.troncal ? ['troncal', 'Es troncal: su VLAN de acceso no aplica']
        : a === 'prender' && x.estado !== 'apagado' ? ['ya_prendido', 'Ya está prendido'] : a === 'apagar' && x.estado === 'apagado' ? ['ya_apagado', 'Ya está apagado'] : (a === 'bounce' || a === 'probar_cable') && x.estado === 'apagado' ? ['puerto_apagado', 'El puerto está apagado']
        : (a === 'poe_apagar' || a === 'poe_reiniciar') && x.poe?.estado === 'apagado' ? ['poe_ya_apagado', 'La energía ya está apagada'] : a === 'poe_prender' && x.poe?.estado !== 'apagado' ? ['poe_ya_prendido', 'La energía ya está prendida'] : null;
      const DE_PUERTO = ['apagar', 'prender', 'bounce', 'descripcion', 'vlan', 'poe_apagar', 'poe_prender', 'poe_reiniciar', 'probar_cable'];
      return [...e.puertos.map((x) => ({ puerto: x.puerto, acciones: DE_PUERTO.filter((a) => !porque(x, a)), aviso: avisoDe(x), motivoNo: null, noAplica: DE_PUERTO.flatMap((accion) => { const m = porque(x, accion); return m ? [{ accion, motivo: m[1], textos: { motivo: { clave: `accion.no_aplica.${m[0]}`, datos: m[2] ?? {} } } }] : []; }),
        programables: x.protegido?.bloquea.length || ['Gi0/8', 'Gi0/2'].includes(x.puerto) ? [] : x.protegido ? DE_PUERTO.filter((a) => ['bounce', 'poe_reiniciar'].includes(a)) : DE_PUERTO, noProgramable: x.protegido?.bloquea.length || ['Gi0/8', 'Gi0/2'].includes(x.puerto) ? `En ${x.puerto} no se programa nada: está protegido` : null, limitadas: porque(x, 'probar_cable') ? [] : [{ accion: 'probar_cable', estado: 'sin_comprobar', motivo: 'No se sabe si el switch permite «Probar cable»: necesita ccdTdrIfAction en su vista de escritura', textos: { motivo: { clave: 'accion.limitada.sin_comprobar', datos: { accion: 'probar_cable', vista: 'ccdTdrIfAction' } } } }] })), { puerto: null, acciones: ['guardar'], aviso: null, motivoNo: null, noAplica: [], limitadas: [], programables: [], noProgramable: 'Guardar no se programa' }];
    },
    ejecutarAccion: ({ b, ses }) => { // como validar() y Ejecutar() del ejecutor, en su orden
      if (b.accion === 'guardar' && b.puerto) no(400, 'puerto', '«guardar» no lleva puerto');
      const x = e.puertos.find((y) => y.puerto === b.puerto), poe = b.accion.startsWith('poe_');
      if (b.accion !== 'guardar') {
        if (!b.puerto) no(400, 'puerto', 'Falta el puerto');
        if (!x) no(400, 'puerto', 'Puerto inexistente');
        if (x.protegido?.bloquea.includes(b.accion)) no(403, 'protegido', `${x.puerto} está protegido para «${b.accion}»: ${x.protegido.aviso}`);
        if (poe && !x.poe) no(400, 'poe', `${x.puerto} no tiene PoE`);
        if (b.accion === 'descripcion' && !/^[\x20-\x7e]{0,64}$/.test(b.valor ?? '')) no(400, 'valor', 'Descripción: hasta 64 caracteres ASCII (sin acentos)');
        if (b.accion === 'vlan' && x.troncal) no(400, 'troncal', `${x.puerto} es troncal: su VLAN de acceso no aplica`);
        if (b.accion === 'vlan' && !D.sw().vlans.includes(Number(b.valor))) no(400, 'valor', `La VLAN ${b.valor} no existe en el switch`);
        if (avisoDe(x) && !b.confirmado) no(428, 'falta_confirmar', avisoDe(x));
      }
      if ([...acciones.values()].some((a) => a.fase === 'en_curso')) { const c = [...acciones.values()].find((a) => a.fase === 'en_curso'); no(409, 'ocupado', `Hay otra acción en curso: ${c.accion}${c.puerto ? ` en ${c.puerto}` : ''}; le quedan unos 40 s`, { id: c.id, accion: c.accion, ...(c.puerto ? { puerto: c.puerto } : {}), inicio: c.inicio, restanteS: 40 }); }
      const resultado = () => { // como legible() del ejecutor
        if (b.accion === 'guardar') return { antes: null, despues: 'guardada', detalle: 'configuración guardada' };
        if (b.accion === 'probar_cable') { // como el ejecutor: el texto en español y los pares para traducirlo
          const pares = [['1-2', 'bien', 12], ['3-6', 'bien', 12], ['4-5', 'abierto', 7], ['7-8', 'roto', 3]].map(([pines, estado, distancia]) => ({ pines, estado, distancia, unidad: 'm', distanciaEs: estado === 'bien' ? 'largo' : 'falla' }));
          const t = pares.map((p) => `par ${p.pines} ${p.estado}${p.estado === 'bien' ? ` (${p.distancia} m)` : ` a ${p.distancia} m`}`).join(' · '), c = { clave: 'accion.cable', datos: { pares } };
          return { antes: null, despues: t, detalle: t, textos: { despues: c, detalle: c } };
        }
        const antes = b.accion === 'descripcion' ? x.descripcion : b.accion === 'vlan' ? String(x.vlan) : poe ? (x.poe.estado === 'apagado' ? 'apagado' : 'prendido') : x.estado === 'apagado' ? 'apagado' : 'arriba';
        const despues = { apagar: 'apagado', prender: 'arriba', bounce: 'arriba', poe_reiniciar: 'prendido', poe_apagar: 'apagado', poe_prender: 'prendido' }[b.accion] ?? String(b.valor);
        return { antes, despues, detalle: /bounce|reiniciar/.test(b.accion) ? `reiniciado: ${despues}` : antes === despues ? `ya estaba: ${despues}` : `${antes || '(vacía)'} → ${despues || '(vacía)'}` };
      };
      const a = { id: randomUUID(), ...(b.switch ? { switch: b.switch } : {}), accion: b.accion, puerto: b.puerto ?? null, fase: 'en_curso', antes: null, despues: null, detalle: '', inicio: new Date().toISOString(), fin: null, duraS: DURA[b.accion] ?? 3, quien: ses?.usuario ?? 'admin' };
      const respuesta = { ...a }, pasos = PASOS[b.accion] ?? [];
      acciones.set(a.id, a); emitir('accion', a);
      pasos.forEach((paso, i) => setTimeout(() => { if (a.fase === 'en_curso') { a.paso = paso; emitir('accion', a); } }, (dura * i) / pasos.length + 30).unref());
      setTimeout(() => {
        Object.assign(a, { fase: 'hecha', ...resultado(), fin: new Date().toISOString() });
        if (b.accion === 'descripcion') x.descripcion = b.valor;
        if (b.accion === 'vlan') x.vlan = Number(b.valor);
        if (b.accion === 'apagar') x.estado = 'apagado';
        if (b.accion === 'prender') x.estado = 'arriba';
        if (b.accion === 'poe_apagar') x.poe = { ...x.poe, estado: 'apagado', watts: 0 };
        if (b.accion === 'poe_prender') x.poe = { ...x.poe, estado: 'buscando', watts: 0 };
        delete a.paso;
        emitir('accion', a);
      }, dura).unref();
      return respuesta;
    },
    accionEstado: ({ p }) => acciones.get(p.accion) ?? no(404, 'no_existe', 'No existe'),
    listarUsuarios: () => usuarios, crearUsuario: ({ b }) => { if (usuarios.some((x) => x.usuario === b.usuario)) no(409, 'ya_existe', `Ya hay un usuario «${b.usuario}»`); const u = { id: randomUUID(), usuario: b.usuario, nombre: b.nombre, rol: b.rol, activo: b.activo ?? true, ultimaEntrada: null }; usuarios.push(u); return u; }, editarUsuario: ({ p, b }) => { const u = usuarios.find((x) => x.id === p.usuario); const { contrasena: _c, ...r } = b; return Object.assign(u, r); }, borrarUsuario: ({ p }) => { usuarios.splice(usuarios.findIndex((x) => x.id === p.usuario), 1); },
    listarSesiones: () => abiertas, cerrarSesion: ({ p }) => { abiertas.splice(abiertas.findIndex((x) => x.id === p.sesion), 1); },
    listarLlavesPared: () => paredes, crearLlavePared: ({ b }) => { const datos = { id: randomUUID(), nombre: b.nombre, idioma: b.idioma ?? 'es', creada: new Date().toISOString(), ultima: null }; paredes.push(datos); return { llave: `pared-${randomUUID()}`, datos }; }, revocarLlavePared: ({ p }) => { paredes.splice(paredes.findIndex((x) => x.id === p.llave), 1); },
    fuentes: () => [['switch', 60], ['ewc', 60], ['sondas', 30], ['internet', 300], ['syslog', 5], ['computadora', 60], ['bambu', 5], ['impresora', 600], ['camaras', 60], ['consumo', 60], ['host', 60], ['descubrimiento', 60]].map(([id, cadaS]) => (id === 'ewc' && ewcSinDatos ? { id, estado: 'caido', ultimaBuena: null, error: 'No contesta por RESTCONF', cadaS } : { id, estado: id === 'camaras' ? 'aviso' : 'ok', ultimaBuena: D.hace(id === 'camaras' ? 14 : 0), error: id === 'camaras' ? 'Tardó más de 10 s en contestar' : null, cadaS, ...(id === 'sondas' && !e.equipos.length ? { nota: 'El inventario no tiene equipos que vigilar: se mide la puerta de enlace (192.0.2.1)', textos: { nota: { clave: 'fuente.sondas.puerta', datos: { ip: '192.0.2.1' } } } } : {}) })).concat([TPLINK_FUENTE[tplinkFuente]()]),
    acerca: () => ({ version: '2026.12.02-abc1234def', commit: 'abc1234', contrato: api.info.version, memoriaMb: 212, cpuPct: 4.1, desde: D.hace(60 * 24 * 3), disponible }),
    exportar: ({ ses }) => { const x = ejemplo('exportar'); return { ...x, tonatiuh: { version: '2026.12.02-abc1234def', commit: 'abc1234', contrato: api.info.version }, exportado: new Date().toISOString(), quien: ses.usuario ?? 'admin', datos: { ...x.datos, equipos: structuredClone(e.equipos), programadas: [...x.datos.programadas, ...programadas.filter((p) => p.activa)] } }; },
    simularImportacion: ({ b, q }) => simular(b, q.get('programadas') === 'true'),
    importar: ({ b }) => { const s = simular(b.archivo, !!b.programadas); if (s.huella !== b.huella) no(409, 'cambio', 'Algo cambió desde el simulacro: vuelve a simularlo'); if (s.conflictos.length) no(409, 'conflicto', `Hay ${s.conflictos.length} conflictos: resuélvelos antes de importar`); aplicar(b.archivo, s); importados++; return { agregados: s.agrega.length, cambiados: s.cambia.length, quitados: s.quita.length, programadas: s.conProgramadas ? s.programadas : 0, antes: `antes-${new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19)}Z.json`, ...((n) => (antesGrande || n ? { avisos: [...(n ? [avisoPorConfirmar(n)] : []), ...(antesGrande ? [{ mensaje: 'Lo de antes pasa de 8 MB: se guardó, pero no se podría volver a importar', textos: { mensaje: { clave: 'importar.aviso.antes_grande', datos: { mb: 8 } } } }] : [])] } : {}))([...s.agrega, ...s.cambia].filter((x) => x.programada?.entra === 'por_confirmar').length) }; },
  };

  const galleta = (c) => /tonatiuh=([^;]+)/.exec(c ?? '')?.[1];
  const servidor = createServer(async (pide, da) => {
    const json = (c, d, h = {}) => { da.writeHead(c, { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store', ...h }); da.end(d === undefined ? '' : JSON.stringify(d)); };
    const url = new URL(pide.url, 'http://x');
    const trozos = [];
    for await (const t of pide) trozos.push(t);
    const crudo = Buffer.concat(trozos), cuerpo = crudo.toString('utf8');
    if (url.pathname === '/__sim') { const c = JSON.parse(cuerpo); if ('silencio' in c) silencio = c.silencio; if ('primerArranque' in c) Object.assign(arranque, { pendiente: c.primerArranque, fallas: 0, ficha: null }); if (c.host) host = c.host; if ('pruebaMal' in c) pruebaMal = c.pruebaMal; if (c.sinPlano) ponerMaqueta({ terreno: [0, 0], pisos: [] }); if (c.duraPrueba) duraPrueba = c.duraPrueba; if (c.sinInventario) e.equipos = []; if ('disponible' in c) disponible = c.disponible; if ('antesGrande' in c) antesGrande = c.antesGrande; if ('tplink' in c) tplinkSim = c.tplink; if ('ewcSinDatos' in c) ewcSinDatos = c.ewcSinDatos; if ('conectorCerca' in c) conectorCerca = c.conectorCerca; if (c.tplinkFuente) tplinkFuente = c.tplinkFuente; if (c.cambioImportar) importados++; /* lo guardado cambió: la huella del simulacro ya no sirve */ if (c.dura) dura = c.dura; if (c.duraTarea) duraTarea = c.duraTarea; if ('tareaMal' in c) tareaMal = c.tareaMal; if (c.bloqueo) Object.assign(bloqueo, c.bloqueo); if ('planMal' in c) planMal = c.planMal; if ('sinVivo' in c) sinVivo = c.sinVivo; if ('switches' in c) switches = c.switches; if ('sotanoLee' in c) sotanoLee = c.sotanoLee; if ('sotanoSinCdp' in c) sotanoSinCdp = c.sotanoSinCdp; if (c.broker === 'aplicado') acusar(); if (c.repetir_plan) emitir('plan', [...planes.values()].at(-1)); if (c.cortar_plan) for (const y of planes.values()) if (y.fase === 'en_curso') { Object.assign(y, { fase: 'revisar', paso: null, renglon: null, fin: new Date().toISOString(), detalle: 'se cortó a la mitad: revisa el puerto', textos: { detalle: { clave: 'planestado.revisar.cortado', datos: {} } } }); for (const r of y.renglones) if (r.hace === 'tonatiuh' && r.cuando) r.resultado = 'no_se_sabe'; ofrece(y); emitir('plan', y); } for (const x of c.pegado ?? []) pegado.add(x); if (c.puerto) Object.assign(puertoDe(c.puerto.puerto), c.puerto); for (const [u, m] of Object.entries(c.paneles ?? {})) paneles.set(u, { abre: null, maximo: { paneles: 12, piezas: 24, bytes: 65536 }, ...m }); if (c.evento) { recientes.push([emitir(c.evento, c.datos), Date.now()]); if (recientes.length > 50) recientes.shift(); } if (c.resumen) emitir('resumen', { ...resumen(), ...(c.resumen === true ? {} : c.resumen) }); if (c.cortar) for (const o of oyentes) o.destroy(); if (c.revision) e.diagrama.revision += 1; if (c.cerrarSesiones) sesiones.clear(); if ('fallar' in c) fallar = c.fallar; for (let i = 0; i < (c.rafaga ?? 0); i++) emitir(...rafaga(i)); return json(200, { n, oyentes: oyentes.size }); }
    const ruta = url.pathname.replace(/^\/api\/v1/, ''), op = ops.find((o) => o.m === pide.method && o.re.test(ruta));
    try {
      if (!op) no(404, 'no_existe', 'No existe');
      const id = galleta(pide.headers.cookie), ses = sesiones.get(id);
      if (!op['x-roles'].includes('publico')) {
        if (!ses) no(401, 'sin_sesion', 'Entra primero');
        if (!op['x-roles'].includes(ses.rol)) no(403, 'sin_permiso', 'Tu rol no puede');
        if (op['x-pin']) { const pin = pide.headers['x-pin']; if (!pin) no(401, 'pin', 'Falta el PIN'); if (pin === '8888') no(423, 'bloqueado', 'PIN bloqueado 15 minutos'); if (pin === '9999') no(401, 'pin', 'Ese PIN no es'); }
      }
      const b = cuerpo && op.operationId !== 'ponerFondoPiso' ? JSON.parse(cuerpo) : {};
      const v = valida.get(op.operationId);
      if (v && !v(b)) no(400, 'forma', `${v.errors[0].instancePath || 'cuerpo'}: ${v.errors[0].message}`);
      if (op.operationId === 'entrar' || op.operationId === 'entrarPared') {
        const rol = op.operationId === 'entrarPared' ? (b.llave?.startsWith('mala') ? null : 'pared') : { admin: 'admin', lector: 'lector' }[b.usuario];
        if (!rol || b.contrasena === 'mala') no(401, 'credencial', 'Usuario o contraseña incorrectos');
        const nueva = randomUUID(), usuario = b.usuario ?? 'pared';
        sesiones.set(nueva, { rol, usuario });
        return json(200, sesion({ rol, usuario }), { 'set-cookie': `__Host-tonatiuh=${nueva}; Path=/; HttpOnly; Secure; SameSite=Strict` });
      }
      if (op.operationId === 'quienSoy') return json(200, sesion(ses));
      if (op.operationId === 'salir') { sesiones.delete(id); da.writeHead(204); return da.end(); }
      if (op.operationId === 'preferenciasPropias') { const antes = prefs.get(ses.usuario)?.idioma ?? 'es', p = { ...b, idioma: b.idioma ?? antes }; prefs.set(ses.usuario, p); return json(200, p); }
      if (op.operationId === 'eventosVivos') {
        da.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-store' });
        const desde = Number(pide.headers['last-event-id'] ?? NaN);
        da.write(': hola\n\n');
        if (Number.isNaN(desde)) { const ya = Date.now() - 2000; for (const [k, t] of cola) if (recientes.some(([id, cuando]) => id === k && cuando >= ya)) da.write(t); }
        if (!Number.isNaN(desde)) { if (cola.length && cola[0][0] > desde + 1) da.write(`event: inventario\ndata: ${JSON.stringify({ objeto: 'todo', id: '', revision: 0 })}\n\n`); for (const [k, t] of cola) if (k > desde) da.write(t); }
        oyentes.add(da); return da.on('close', () => oyentes.delete(da));
      }
      if (op.operationId === 'portadaBambu') no(404, 'no_existe', 'Sin portada');
      if (op.operationId === 'fondoPiso') { const f = fondos.get(op.re.exec(ruta).groups.piso) ?? no(404, 'no_existe', 'Ese piso no tiene fondo'); da.writeHead(200, { 'content-type': f.meta.tipo, 'cache-control': 'private, max-age=31536000, immutable' }); return da.end(f.bytes); }
      if (op.operationId === 'ponerFondoPiso') { const piso = op.re.exec(ruta).groups.piso; return json(200, ponerFondo(piso, crudo)); }
      if (op.operationId === 'exportarPlano' || op.operationId === 'exportarPlanos') { da.writeHead(200, { 'content-type': 'image/svg+xml' }); return da.end('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 1000"><rect width="800" height="1000" fill="none" stroke="#888"/></svg>'); }
      if (op.operationId === 'descargarRespaldo') { const m = op.re.exec(ruta); da.writeHead(200, { 'content-type': 'application/octet-stream' }); return da.end(config(m.groups.respaldo).join('\n')); }
      if (op.operationId === 'exportarBitacora') { da.writeHead(200, { 'content-type': 'application/x-ndjson' }); return da.end(D.bitacora.map((x) => JSON.stringify(x)).join('\n')); }
      if (fallar[op.operationId]) no(...fallar[op.operationId]);
      const c = Number(Object.keys(op.responses).find((x) => x.startsWith('2')));
      // ?switch= o `switch` en el cuerpo: el otro switch presta sus puertos mientras contesta (los manejadores del switch no esperan nada).
      const clave = url.searchParams.get('switch') ?? b.switch;
      if (clave && clave !== 'switch' && !(switches && clave === 'sotano')) no(404, 'no_existe', `No hay un switch «${clave}»`);
      const suyos = e.puertos;
      if (clave === 'sotano') e.puertos = sotano;
      // Como el núcleo: planes y simulacro, solo en el principal; a un switch que solo se lee no se le manda nada.
      if (clave === 'sotano' && (op.operationId === 'simulacro' || op.operationId === 'aplicarPlan')) { e.puertos = suyos; no(409, 'solo_acciones', SOLO('sotano')[0]); }
      if (clave === 'sotano' && sotanoLee && (op.operationId === 'ejecutarAccion' || op.operationId === 'programar')) { e.puertos = suyos; no(409, 'sin_escritura', 'El switch «sotano» solo se lee: el ejecutor no lo tiene configurado para escribir'); }
      if (clave === 'sotano' && sotanoSinCdp && (op.operationId === 'ejecutarAccion' || op.operationId === 'programar')) { e.puertos = suyos; no(503, 'ejecutor', SIN_CDP[0]); }
      let r;
      try { r = op.operationId in H ? await H[op.operationId]({ p: op.re.exec(ruta).groups ?? {}, q: url.searchParams, b, ses, pin: pide.headers['x-pin'] ?? null }) : c === 204 ? undefined : ejemplo(op.operationId); } finally { e.puertos = suyos; }
      if (clave === 'sotano' && op.operationId === 'plantillasPuerto') for (const x of r.plantillas) Object.assign(x, { motivoNo: SOLO('sotano')[0], textos: { ...x.textos, motivoNo: SOLO('sotano')[1] } });
      if (clave === 'sotano' && sotanoLee && op.operationId === 'accionesDisponibles') r = r.filter((x) => x.puerto !== null).map((x) => ({ ...x, acciones: [], motivoNo: LEE[0], programables: [], noProgramable: LEE[0], textos: { motivoNo: LEE[1] } }));
      if (clave === 'sotano' && sotanoSinCdp && op.operationId === 'accionesDisponibles') r = r.map((x) => ({ ...x, acciones: [], motivoNo: SIN_CDP[0], programables: [], noProgramable: SIN_CDP[0], textos: { motivoNo: SIN_CDP[1] } }));
      if (r === undefined) { da.writeHead(204); return da.end(); }
      json(c, r);
    } catch (f) {
      if (!(f instanceof Falla)) console.error(f);
      json(f.c ?? 500, { codigo: f.codigo ?? 'interno', mensaje: f.message, ...(f.detalle ? { detalle: f.detalle } : {}), ...(f.textos ? { textos: f.textos } : {}), idPeticion: randomUUID() });
    }
  });
  const sesion = (x) => ({ usuario: x.usuario, rol: x.rol, expira: new Date(Date.now() + 432e5).toISOString(), preferencias: prefs.get(x.usuario) ?? { tema: 'oro', nivel: 'auto', reducirMovimiento: false, idioma: 'es' } });
  const reloj = [
    setInterval(() => emitir('latido', { cuando: new Date().toISOString() }), 15000),
    setInterval(() => { if (silencio) return; for (const p of e.puertos) if (p.estado === 'arriba') { p.entradaBps = Math.round(p.entradaBps * (0.8 + Math.random() * 0.42)); p.salidaBps = Math.round(p.salidaBps * (0.8 + Math.random() * 0.42)); } emitir('trafico', { cuando: new Date().toISOString(), puertos: e.puertos.map((p) => ({ puerto: p.puerto, entradaBps: p.entradaBps, salidaBps: p.salidaBps })) }); const r = resumen(); r.internet = { ...r.internet, latenciaMs: 10 + Math.round(Math.random() * 6), consumoBajadaBps: e.puertos[0].entradaBps, consumoSubidaBps: e.puertos[0].salidaBps }; emitir('resumen', r); }, 10000),
  ];
  servidor.on('close', () => reloj.forEach(clearInterval));
  return { servidor, manejadores: H, ponerTplink: (v = true) => { tplinkSim = v; } }; // para la prueba de unidad de la ficha del TP-Link
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const { servidor } = crear();
  servidor.listen(Number(process.env.PUERTO || 4010), '127.0.0.1', () => console.log(`simulador en http://127.0.0.1:${servidor.address().port}/api/v1`));
}
