// Palabras que el servidor manda como valor (estados, colores, calidades): se traducen por valor. Lo que no esté aquí se enseña como llegó.
import { tr, type Key } from './language.svelte';

const VALUES: Record<string, Extract<Key, `common.v_${string}`>> = {
  'up': 'common.v_up',
  'down': 'common.v_down',
  'off': 'common.v_off',
  'free': 'common.v_free',
  'searching': 'common.v_searching',
  'delivering': 'common.v_delivering',
  'failure': 'common.v_failure',
  'test': 'common.v_test',
  'other_fault': 'common.v_other_fault',
  'on': 'common.v_on',
  'full': 'common.v_full',
  'half': 'common.v_half',
  'idle': 'common.v_idle',
  'preparing': 'common.v_preparing',
  'laminating': 'common.v_laminating',
  'starting': 'common.v_starting',
  'printing': 'common.v_printing',
  'paused': 'common.v_paused',
  'finished': 'common.v_finished',
  'failed': 'common.v_failed',
  'black': 'common.v_black',
  'cyan': 'common.v_cyan',
  'magenta': 'common.v_magenta',
  'yellow': 'common.v_yellow',
  'ready': 'common.v_ready',
  'stopped': 'common.v_stopped',
  unknown: 'common.v_unknown',
  clients: 'common.v_clients',
  'packets/h': 'common.v_packets_h',
  cable: 'common.v_cable',
  logical: 'common.v_logical',
  'sin corridas': 'common.v_no_runs',
  'good': 'common.v_good',
  'regular': 'common.v_regular',
  'bad': 'common.v_bad',
  'auditLog': 'common.v_auditLog',
  'fixed': 'common.v_fixed',
  'reservation': 'common.v_reservation',
};
/** Al PoE no se le dice «shut down». */
export const poeValue = (v: string) => (v === 'off' ? tr('common.v_poe_off') : value(v));
export function value(v: string): string;
export function value(v: string | null | undefined): string | null | undefined;
export function value(v: string | null | undefined) { const k = v == null ? undefined : (Object.hasOwn(VALUES, v.toLowerCase()) ? VALUES[v.toLowerCase()] : undefined); return k === undefined ? v : v![0] === v![0]!.toLowerCase() ? tr(k) : tr(k).charAt(0).toUpperCase() + tr(k).slice(1); }
