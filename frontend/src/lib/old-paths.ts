// 0.3's routes, in Spanish, and the 0.4 route for each (glossary «frontend routes»). Longest first; ids and MACs after them stay.
const OLD: [string, string][] = ([
  ['/red/expediente', '/network/record'],
  ['/equipos/aparatos/agregar', '/devices/connectors/add'],
  ['/operacion/incidentes', '/operations/incidents'],
  ['/operacion/tendencias', '/operations/trends'],
  ['/red/switch/plantilla', '/network/switch/template'],
  ['/equipos/por-aprobar', '/devices/pending'],
  ['/operacion/auditoria', '/operations/audit'],
  ['/operacion/proveedor', '/operations/provider'],
  ['/operacion/respaldos', '/operations/backups'],
  ['/operacion/bitacora', '/operations/audit-log'],
  ['/operacion/metricas', '/operations/metrics'],
  ['/equipos/en-tu-red', '/devices/on-your-network'],
  ['/equipos/presencia', '/devices/presence'],
  ['/operacion/cambios', '/operations/changes'],
  ['/operacion/energia', '/operations/power'],
  ['/operacion/reporte', '/operations/report'],
  ['/ajustes/importar', '/settings/import'],
  ['/ajustes/sesiones', '/settings/sessions'],
  ['/ajustes/usuarios', '/settings/users'],
  ['/equipos/aparatos', '/devices/connectors'],
  ['/operacion/tiempo', '/operations/timeline'],
  ['/ajustes/fuentes', '/settings/sources'],
  ['/primer-arranque', '/first-run'],
  ['/red/direcciones', '/network/addresses'],
  ['/red/programados', '/network/scheduled-changes'],
  ['/ajustes/acerca', '/settings/about'],
  ['/ajustes/pared', '/settings/wall'],
  ['/ajustes/plano', '/settings/floor-plan'],
  ['/equipos/guias', '/devices/guides'],
  ['/red/distancia', '/network/distance'],
  ['/equipos/alta', '/devices/new'],
  ['/red/vecinos', '/network/neighbors'],
  ['/red/switch', '/network/switch'],
  ['/operacion', '/operations'],
  ['/red/wifi', '/network/wifi'],
  ['/ajustes', '/settings'],
  ['/camaras', '/cameras'],
  ['/equipos', '/devices'],
  ['/paneles', '/panels'],
  ['/pared', '/wall'],
  ['/red', '/network'],
] as [string, string][]).sort((a, b) => b[0].length - a[0].length);

/** The 0.4 path for a 0.3 one, or null if it isn't one. */
export function newPath(path: string): string | null {
  for (const [a, b] of OLD) if (path === a || path.startsWith(`${a}/`)) return b + path.slice(a.length);
  return null;
}

// 0.3's query parameters, and the values that were words (glossary «frontend routes»).
const PARAMS: Record<string, string> = { clave: 'key', puerto: 'port', mes: 'month', conector: 'connector', desde: 'since', etiqueta: 'label', garantia: 'warranty', agrupa: 'groups', emisor: 'sender', severidad: 'severity', equipo: 'device', plantilla: 'template' };
const SIDE = { ahora: 'now', arranque: 'start' };
const VALUES: Record<string, Record<string, string>> = { warranty: { pronto: 'soon', vencida: 'expired' }, groups: { etiqueta: 'label' }, a: SIDE, b: SIDE };
/** The whole 0.4 address for a 0.3 one (path, query and fragment), or null if it isn't one. The wall still reads its 0.3 «#llave=». */
export function newAddress(path: string, search: string, hash: string): string | null {
  const p = newPath(path);
  if (!p) return null;
  const q = new URLSearchParams();
  for (const [k, v] of new URLSearchParams(search)) { const n = PARAMS[k] ?? k; q.append(n, VALUES[n]?.[v] ?? v); }
  const s = q.toString();
  return p + (s ? `?${s}` : '') + hash;
}
