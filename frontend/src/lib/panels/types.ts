// Las piezas de un panel. Lista cerrada.
import { tr } from '#lib/language/language.svelte';
import type { E } from '#lib/api/client';

export type Piece = E['Piece'];
export type Type = Piece['type'];
export const TYPE: Record<Type, { name: () => string; icon: string; width: number; height: number }> = {
  cameras: { name: () => tr('panels.cameras'), icon: 'cameras', width: 2, height: 2 }, floorPlan: { name: () => tr('panels.floorPlan'), icon: 'home', width: 2, height: 3 }, presence: { name: () => tr('panels.presence'), icon: 'user', width: 1, height: 1 },
  internet: { name: () => tr('panels.internet'), icon: 'internet', width: 1, height: 1 }, states: { name: () => tr('panels.deviceStatus'), icon: 'devices', width: 1, height: 2 }, number: { name: () => tr('panels.oneFigure'), icon: 'operations', width: 1, height: 1 },
  chart: { name: () => tr('panels.oneChart'), icon: 'operations', width: 2, height: 2 }, port: { name: () => tr('panels.port'), icon: 'switch', width: 1, height: 1 }, print: { name: () => tr('panels.n3dPrint'), icon: 'printer3d', width: 1, height: 1 }, serve: { name: () => tr('panels.needsAttention'), icon: 'warning', width: 1, height: 2 },
};
export const TYPES = Object.keys(TYPE) as Type[];
export const pieceName = (p: Piece) => p.title || (Object.hasOwn(TYPE, p.type) ? TYPE[p.type].name() : p.type);
/** Nueva, con lo que su tipo pide para guardarse. */
export function fresh(type: Type): Piece {
  const { width, height } = TYPE[type], p: Piece = { id: crypto.randomUUID().slice(0, 8), type, width, height, title: null };
  if (type === 'cameras') p.cameras = [];
  if (type === 'chart') p.hours = 24;
  return p;
}
/** Le falta algo para poder guardarse. */
export const incomplete = (p: Piece) => (p.type === 'cameras' && !p.cameras?.length) || ((p.type === 'number' || p.type === 'chart') && !p.metric) || (p.type === 'port' && !p.port);
export const SCENE_ICON: Record<E['Scene']['icon'], () => string> = { moon: () => tr('panels.moon'), sun: () => tr('panels.sun'), logout: () => tr('panels.leaving'), arrive: () => tr('panels.arriving'), cinema: () => tr('panels.cinema'), meal: () => tr('panels.meal'), job: () => tr('panels.work'), alert: () => tr('panels.alert') };
