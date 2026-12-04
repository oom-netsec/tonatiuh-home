// Reactivar y borrar: los mismos desde la lista de retirados y desde el expediente.
import { di } from '#lib/idioma/idioma.svelte';
import { api, pedir, type E } from '#lib/api/cliente';
import { refrescar } from '#lib/estado/recurso.svelte';
import { ui } from '#lib/estado/ui.svelte';

const pidiendo = new Set<string>(); // un segundo toque antes de que conteste no pide otra vez
export async function reactivar(e: E['Equipo']) {
  if (pidiendo.has(e.id)) return;
  pidiendo.add(e.id);
  await ui.intentar(async () => { await pedir(api.DELETE('/equipos/{equipo}/retiro', { params: { path: { equipo: e.id } } })); refrescar('inventario'); }, di('equipos.vueltaUso'));
  pidiendo.delete(e.id);
}
export const borrar = (e: E['Equipo'], luego?: () => void) => (ui.confirma = { titulo: di('equipos.borrarSiempre', { nombre: e.nombre }), texto: di('equipos.borraEquipoHistorialEsto'), boton: di('equipos.borrarSiempre2'), peligro: true, escribir: e.nombre, hacer: async (confirmo) => { await pedir(api.DELETE('/equipos/{equipo}', { params: { path: { equipo: e.id }, query: { confirmo } } })); refrescar('inventario'); ui.avisar(di('equipos.borrado')); luego?.(); } });
