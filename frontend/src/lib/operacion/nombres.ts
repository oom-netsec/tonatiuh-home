// Los nombres internos del servidor (series/claves.go, lectura.go), como se leen.
import { di } from '#lib/idioma/idioma.svelte';
import { enPuerto } from '#lib/red/switches';
export const FUENTE: Record<string, string> = {
  get switch() { return di('operacion.switch'); }, get tplink() { return di('comun.tplink'); }, get ewc() { return di('operacion.controladorWiFi'); }, get vecinos() { return di('operacion.redesVecinas'); }, get sondas() { return di('operacion.vigilancia'); }, get internet() { return di('operacion.internet'); }, get velocidad() { return di('operacion.pruebaVelocidad'); }, get consumo() { return di('operacion.consumoModem'); }, get computadora() { return di('operacion.computadora'); },
  get impresora() { return di('operacion.impresoraTinta'); }, get host() { return di('operacion.servidor'); }, get descubrimiento() { return di('operacion.descubrimiento'); }, get camaras() { return di('operacion.camaras'); }, get syslog() { return di('operacion.syslog'); }, get bambu() { return di('operacion.impresora3d'); },
};
const FIJA: Record<string, string> = {
  get 'net.latencia'() { return di('operacion.latenciaInternet'); }, get 'net.puerta.latencia'() { return di('operacion.puertaLatencia'); }, get 'net.puerta.perdida'() { return di('operacion.puertaPerdida'); }, get 'net.perdida'() { return di('operacion.perdidaInternet'); }, get 'net.internet'() { return di('operacion.hayInternet'); }, get 'net.modem'() { return di('operacion.modemContesta'); }, get 'net.proveedor_falla'() { return di('operacion.fallaProveedor'); }, get 'net.bajada'() { return di('operacion.velocidadBajada'); }, get 'net.subida'() { return di('operacion.velocidadSubida'); },
  get 'net.consumo_bajada'() { return di('operacion.bajandoAhora'); }, get 'net.consumo_subida'() { return di('operacion.subiendoAhora'); }, get 'sw.temperatura'() { return di('operacion.temperaturaSwitch'); }, get 'sw.cpu'() { return di('operacion.procesadorSwitch'); }, get 'sw.poe_w'() { return di('operacion.poeSwitch'); }, get 'host.temperatura'() { return di('operacion.temperaturaServidor'); }, get 'host.bajo_voltaje'() { return di('operacion.bajoVoltajeServidor'); },
};
const DE: Record<string, string> = { get cpu() { return di('operacion.procesador'); }, get ram() { return di('operacion.memoria'); }, get latencia() { return di('operacion.latencia'); }, get perdida() { return di('operacion.perdida'); } };
export function metrica(clave: string, equipo: (id: string) => string | undefined, cliente?: (mac: string) => string | undefined): string {
  if (FIJA[clave]) return FIJA[clave];
  // `sw.` el principal, `sw-<clave>.` los demás; el puerto se llama como lo diga el switch.
  let m = /^sw(?:-([a-z][a-z0-9-]{0,23}))?\.([A-Za-z0-9][A-Za-z0-9./:-]{0,31})\.(entrada|salida|poe_uso_w|descartes)$/.exec(clave);
  if (m) return di(({ entrada: 'operacion.entra', salida: 'operacion.sale', poe_uso_w: 'operacion.poe', descartes: 'operacion.descartesHora' } as const)[m[3] as 'entrada'], { puerto: enPuerto(m[2]!, m[1]) });
  if ((m = /^sw-([a-z][a-z0-9-]{0,23})\.(temperatura|cpu|poe_w)$/.exec(clave))) return di('operacion.metricaDe', { metrica: { temperatura: di('operacion.temperatura'), cpu: DE.cpu, poe_w: di('operacion.poeSolo') }[m[2]!], equipo: m[1] });
  if ((m = /^wifi\.([0-9a-f:]{17})\.rssi$/.exec(clave))) return di('operacion.senal', { cliente: cliente?.(m[1]!) ?? m[1] });
  if ((m = /^ap\.([^.]+)\.clientes$/.exec(clave))) return di('operacion.clientesEn', { ap: m[1] });
  if ((m = /^ap\.([^.]+)\.([0-9.]+)\.uso_canal$/.exec(clave))) return di('operacion.usoCanalGhz', { ap: m[1], banda: m[2] });
  if ((m = /^(?:pc|eq)\.([0-9a-f-]+)\.(cpu|ram|latencia|perdida)$/.exec(clave))) return di('operacion.metricaDe', { metrica: DE[m[2]!], equipo: equipo(m[1]!) ?? di('operacion.equipoRetirado') });
  return clave;
}
