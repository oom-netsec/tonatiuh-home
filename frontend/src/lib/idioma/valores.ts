// Palabras que el servidor manda como valor (estados, colores, calidades): se traducen por valor. Lo que no esté aquí se enseña como llegó.
import { di, type Clave } from './idioma.svelte';

const VALORES: Record<string, Extract<Clave, `comun.v_${string}`>> = {
  'arriba': 'comun.v_arriba',
  'abajo': 'comun.v_abajo',
  'apagado': 'comun.v_apagado',
  'libre': 'comun.v_libre',
  'buscando': 'comun.v_buscando',
  'entregando': 'comun.v_entregando',
  'falla': 'comun.v_falla',
  'prueba': 'comun.v_prueba',
  'otra falla': 'comun.v_otra_falla',
  'prendido': 'comun.v_prendido',
  'full': 'comun.v_full',
  'half': 'comun.v_half',
  'en espera': 'comun.v_en_espera',
  'preparando': 'comun.v_preparando',
  'laminando': 'comun.v_laminando',
  'iniciando': 'comun.v_iniciando',
  'imprimiendo': 'comun.v_imprimiendo',
  'en pausa': 'comun.v_en_pausa',
  'terminada': 'comun.v_terminada',
  'falló': 'comun.v_fallo',
  'negro': 'comun.v_negro',
  'cian': 'comun.v_cian',
  'magenta': 'comun.v_magenta',
  'amarillo': 'comun.v_amarillo',
  'lista': 'comun.v_lista',
  'detenida': 'comun.v_detenida',
  desconocido: 'comun.v_desconocido',
  clientes: 'comun.v_clientes',
  cable: 'comun.v_cable',
  logico: 'comun.v_logico',
  'sin corridas': 'comun.v_sin_corridas',
  'buena': 'comun.v_buena',
  'regular': 'comun.v_regular',
  'mala': 'comun.v_mala',
  'bitácora': 'comun.v_bitacora',
  'fija': 'comun.v_fija',
  'reserva': 'comun.v_reserva',
};
/** Al PoE no se le dice «shut down». */
export const valorPoe = (v: string) => (v === 'apagado' ? di('comun.v_poe_apagado') : valor(v));
export function valor(v: string): string;
export function valor(v: string | null | undefined): string | null | undefined;
export function valor(v: string | null | undefined) { const k = v == null ? undefined : (Object.hasOwn(VALORES, v.toLowerCase()) ? VALORES[v.toLowerCase()] : undefined); return k === undefined ? v : v![0] === v![0]!.toLowerCase() ? di(k) : di(k).charAt(0).toUpperCase() + di(k).slice(1); }
