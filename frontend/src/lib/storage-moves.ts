// What 0.3 saved in the browser, and where 0.4 keeps it. Imported first by the modules that read storage when they load.
import { migrateStorage, type Moves } from './storage-migration';

const ORDER: Record<string, string> = { fuentes: 'sources', pared: 'wall', sesiones: 'sessions', usuarios: 'users', equipos: 'devices', bitacora: 'auditLog',
  syslog: 'syslog', energia: 'power', metricas: 'metrics', 'proveedor-dia': 'provider-day', 'proveedor-mes': 'provider-month', respaldos: 'backups',
  direcciones: 'addresses', switch: 'switch', vecinos: 'neighbors', wifi: 'wifi' };

export const MOVES_0_3: Moves = {
  'tonatiuh.tema': { to: 'tonatiuh.theme', value: (v) => ({ oro: 'gold', marfil: 'ivory' })[v] ?? v },
  'tonatiuh.idioma': { to: 'tonatiuh.language' },
  'tonatiuh.techo': { to: 'tonatiuh.ceiling', value: (v) => (v === 'tresd' ? '3d' : v) },
  'tonatiuh.camaras': { to: 'tonatiuh.cameras' },
  'tonatiuh.energia.precio': { to: 'tonatiuh.power.price' },
  'tonatiuh.energia.wh': { to: 'tonatiuh.power.wh' },
  'tonatiuh.energia.otros': { to: 'tonatiuh.power.others' },
  // A sort order keeps its direction; a column that has another name in 0.4 is ignored by the table, as any unknown one.
  ...Object.fromEntries(Object.entries(ORDER).map(([a, b]) => [`tonatiuh.orden.${a}`, { to: `tonatiuh.order.${b}` }])),
};

try { migrateStorage(typeof localStorage === 'undefined' ? undefined : localStorage, MOVES_0_3); } catch { /* no storage */ }
