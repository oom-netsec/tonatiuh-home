// Reactivar y borrar: los mismos desde la lista de retirados y desde el expediente.
import { tr } from '#lib/language/language.svelte';
import { api, request, type E } from '#lib/api/client';
import { refresh } from '#lib/state/resource.svelte';
import { ui } from '#lib/state/ui.svelte';

const requesting = new Set<string>(); // un segundo toque antes de que conteste no pide otra vez
export async function reactivate(e: E['Device']) {
  if (requesting.has(e.id)) return;
  requesting.add(e.id);
  await ui.attempt(async () => { await request(api.DELETE('/devices/{device}/retirement', { params: { path: { device: e.id } } })); refresh('inventory'); }, tr('devices.backUse'));
  requesting.delete(e.id);
}
export const remove = (e: E['Device'], later?: () => void) => (ui.confirms = { title: tr('devices.deleteForever', { name: e.name }), text: tr('devices.deviceHistoryDeletedCant'), button: tr('devices.deleteForever2'), danger: true, write: e.name, run: async (confirm) => { await request(api.DELETE('/devices/{device}', { params: { path: { device: e.id }, query: { confirm } } })); refresh('inventory'); ui.notify(tr('devices.deleted')); later?.(); } });
