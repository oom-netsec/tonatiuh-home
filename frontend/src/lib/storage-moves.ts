// What 0.3 saved in the browser, and where 0.4 keeps it. Imported first by the modules that read storage when they load.
import { migrateStorage, type Moves } from './storage-migration';

const ORDER: Record<string, string> = { fuentes: 'sources', pared: 'wall', sesiones: 'sessions', usuarios: 'users', equipos: 'devices', bitacora: 'auditLog',
  syslog: 'syslog', energia: 'power', metricas: 'metrics', 'proveedor-dia': 'provider-day', 'proveedor-mes': 'provider-month', respaldos: 'backups',
  direcciones: 'addresses', switch: 'switch', vecinos: 'neighbors', wifi: 'wifi' };

// Each table's columns that 0.4 renamed (audit 0.4 M23); the rest kept their id.
const COLUMNS: Record<string, Record<string, string>> = {
  sources: { fuente: 'source', estado: 'state', cada: 'every', ultima: 'last', detalle: 'detail' }, wall: { pantalla: 'screen', idioma: 'language', creada: 'created', ultima: 'last' },
  sessions: { aparato: 'device', usuario: 'user', desde: 'since', abierta: 'isOpen', ultima: 'last' }, users: { nombre: 'name', usuario: 'user', papel: 'role', ultima: 'last' },
  devices: { equipo: 'device', estado: 'state', direccion: 'address', conectado: 'connected', dueno: 'owner', visto: 'seen' }, auditLog: { cuando: 'when', quien: 'who', que: 'what' },
  syslog: { cuando: 'when', emisor: 'sender', severidad: 'severity', mensaje: 'message' }, power: { puerto: 'port', equipo: 'device', consumo: 'usage', mes: 'month' },
  metrics: { dia: 'day', nuevos: 'new', saltos: 'hops', caidas: 'outages' }, backups: { tomado: 'taken', como: 'how', tamano: 'size' }, addresses: { nombre: 'name', bloque: 'block', modo: 'mode', vista: 'view' },
  switch: { puerto: 'port', conectado: 'connected', enlace: 'link', entra: 'enters', sale: 'exits', errores: 'errors', descartes: 'discards' },
  neighbors: { red: 'network', banda: 'band', canal: 'channel', senal: 'signal', oye: 'hears' }, wifi: { equipo: 'device', senal: 'signal', punto: 'point', red: 'network', banda: 'band', velocidad: 'speed', desde: 'since' },
  'provider-day': { periodo: 'period', medido: 'measured', sin: 'no', casa: 'home', baja: 'low', sube: 'up' }, 'provider-month': { periodo: 'period', medido: 'measured', sin: 'no', casa: 'home', baja: 'low', sube: 'up' },
};
const column = (table: string, v: string) => { try { const o = JSON.parse(v) as { col?: string }; const c = o.col && COLUMNS[table]?.[o.col]; return c ? JSON.stringify({ ...o, col: c }) : v; } catch { return v; } };

export const MOVES_0_3: Moves = {
  'tonatiuh.tema': { to: 'tonatiuh.theme', value: (v) => ({ oro: 'gold', marfil: 'ivory' })[v] ?? v },
  'tonatiuh.idioma': { to: 'tonatiuh.language' },
  'tonatiuh.techo': { to: 'tonatiuh.ceiling', value: (v) => (v === 'tresd' ? '3d' : v) },
  'tonatiuh.camaras': { to: 'tonatiuh.cameras' },
  'tonatiuh.energia.precio': { to: 'tonatiuh.power.price' },
  'tonatiuh.energia.wh': { to: 'tonatiuh.power.wh' },
  'tonatiuh.energia.otros': { to: 'tonatiuh.power.others' },
  // A sort order keeps its direction, and its column under the 0.4 id.
  ...Object.fromEntries(Object.entries(ORDER).map(([a, b]) => [`tonatiuh.orden.${a}`, { to: `tonatiuh.order.${b}`, value: (v: string) => column(b, v) }])),
};

try { migrateStorage(typeof localStorage === 'undefined' ? undefined : localStorage, MOVES_0_3); } catch { /* no storage */ }
