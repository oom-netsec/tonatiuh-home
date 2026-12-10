import { tr, language, REGION } from '#lib/language/language.svelte';
import { byLanguage } from '#lib/format';
import type { E } from '#lib/api/client';
import { withSw } from './switches';

/** Cómo salió una corrida. «No se hizo» nunca se disfraza de hecha. */
export const OUTCOME: Record<E['ScheduledChangeRun']['result'], { icon: string; class: string; says: () => string }> = {
  done: { icon: 'ok', class: 't-ok', says: () => tr('network.done3') }, failed: { icon: 'down', class: 'down-t', says: () => tr('network.failed') },
  not_done: { icon: 'warning', class: 'warning-t', says: () => tr('network.notDone') }, in_progress: { icon: 'clock', class: 'dim', says: () => tr('network.runningNow') },
};
export const schedulePath = (port: string, sw?: string) => withSw('/network/scheduled-changes', { port }, sw);

export const DAYS = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'] as const;
export const dayName = (d: string) => new Intl.DateTimeFormat(REGION[language.current], { weekday: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + DAYS.indexOf(d as (typeof DAYS)[number])))); // 2024-01-01 fue lunes
const joins = byLanguage((x) => new Intl.ListFormat(x, { type: 'conjunction' }));
/** Cuándo le toca, en la zona de la casa; si no es la de este aparato, la dice. Lo usan Programados y el simulacro de importar. */
export const saysWhen = (c: E['When'], z: string) => (c.type === 'once' ? tr('common.aTime', { when: new Intl.DateTimeFormat(REGION[language.current], { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(`${c.date}T12:00:00Z`)), hour: c.hour }) : tr('common.everyWeek', { days: joins().format((c.days ?? []).map(dayName)), hour: c.hour })) + (z === Intl.DateTimeFormat().resolvedOptions().timeZone ? '' : ` (${z})`);
