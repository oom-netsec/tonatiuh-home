// Las acciones del switch (contrato/acciones.yaml): qué dicen y cómo se piden.
import { di } from '#lib/idioma/idioma.svelte';
import { api, Falla, pedir, type E } from '#lib/api/cliente';
import { ui } from '#lib/estado/ui.svelte';
import { refrescar } from '#lib/estado/recurso.svelte';
import { ACCION, curso, resultado } from '#lib/estado/curso.svelte';
import { vivo } from '#lib/estado/vivo.svelte';
import { deSw } from './switches';
import { lineasCable } from './cable';

export type Nombre = E['Accion']['accion'];
export const TEXTO: Record<Nombre, { nombre: string; que: string; peligro?: boolean }> = {
  apagar: { get nombre() { return ACCION.apagar; }, get que() { return di('red.apagaPuertoEsteConectado'); }, peligro: true },
  prender: { get nombre() { return ACCION.prender; }, get que() { return di('red.vuelvePrenderPuerto'); } },
  bounce: { get nombre() { return ACCION.bounce; }, get que() { return di('red.apagaPuertoEsperaPrende'); }, peligro: true },
  descripcion: { get nombre() { return ACCION.descripcion; }, get que() { return di('red.cambiaDescripcionPuertoSwitch'); } },
  vlan: { get nombre() { return ACCION.vlan; }, get que() { return di('red.cambiaVlanAccesoPuerto'); } },
  poe_apagar: { get nombre() { return ACCION.poe_apagar; }, get que() { return di('red.cortaEnergiaEquipoConectado'); }, peligro: true },
  poe_prender: { get nombre() { return ACCION.poe_prender; }, get que() { return di('red.vuelveDarEnergiaPuerto'); } },
  poe_reiniciar: { get nombre() { return ACCION.poe_reiniciar; }, get que() { return di('red.cortaEnergiaRegresaEquipo'); }, peligro: true },
  probar_cable: { get nombre() { return ACCION.probar_cable; }, get que() { return di('red.mideCadaParCuantos'); } },
  guardar: { get nombre() { return ACCION.guardar; }, get que() { return di('red.guardaConfiguracionActualProximo'); } },
};

/** Los dos menús, siempre completos y en este orden. */
export const RAPIDAS: readonly Nombre[] = ['prender', 'apagar', 'bounce', 'poe_reiniciar'];
export const CONFIGS: readonly Nombre[] = ['descripcion', 'vlan', 'poe_prender', 'poe_apagar', 'probar_cable'];

/** Por qué esa acción no se puede ahora en ese puerto; nulo si se puede. Lo dice el núcleo. */
export function porQueNo(a: Nombre, d: E['AccionDisponible'] | undefined, sinLista?: string): string | null {
  if (curso.motivo) return curso.motivo;
  if (!d) return sinLista ?? di('red.noSeSabeQue');
  if (d.motivoNo) return d.motivoNo;
  if (d.acciones.includes(a)) return null;
  return d.noAplica?.find((x) => x.accion === a)?.motivo ?? di('red.switchNoPermite');
}
/** Se puede pedir, pero no se sabe si el switch la deja. */
export const enDuda = (a: Nombre, d: E['AccionDisponible'] | undefined) => d?.limitadas?.find((x) => x.accion === a && x.estado === 'sin_comprobar')?.motivo;

/** Lo cambiado se ve hasta que el recolector vuelve a leerlo (descripción y VLAN, cada minuto) y eso no trae evento propio: se refresca con cada lectura. */
function alDia() {
  refrescar('switch');
  const no = vivo.al('trafico', () => refrescar('switch'));
  setTimeout(no, 75_000);
}

/** El 409 dice con qué (contrato 1.4); si no lo dice, queda solo su mensaje. */
function ocupado(f: Falla) {
  const d = f.detalle;
  if (f.codigo !== 'ocupado' || typeof d?.id !== 'string' || typeof d.accion !== 'string' || !(d.accion in ACCION)) return;
  const inicio = typeof d.inicio === 'string' ? d.inicio : new Date().toISOString(), lleva = (Date.now() + curso.desfase - Date.parse(inicio)) / 1000;
  curso.llega({ id: d.id, accion: d.accion as Nombre, puerto: typeof d.puerto === 'string' ? d.puerto : null, fase: 'en_curso', antes: null, despues: null, detalle: '', inicio, fin: null, duraS: typeof d.restanteS === 'number' ? Math.max(1, Math.round(lleva + d.restanteS)) : undefined });
}

/** `clave`: el switch, si no es el principal (contrato 1.12). */
export function pedirAccion(accion: Nombre, puerto: E['Puerto'] | null, sw: E['Switch'], disponible?: E['AccionDisponible'], clave?: string) {
  const t = TEXTO[accion], quien = puerto?.puerto ?? null;
  ui.pin = {
    titulo: puerto ? `${t.nombre}: ${puerto.puerto}${puerto.descripcion ? `, ${puerto.descripcion}` : ''}` : t.nombre,
    bloqueo: () => curso.motivo, texto: [t.que, enDuda(accion, disponible)].filter(Boolean).join(' '), boton: t.nombre, peligro: t.peligro, aviso: disponible?.aviso, // el ejecutor pide confirmar cualquier acción de un puerto con aviso
    campo: accion === 'descripcion' ? { etiqueta: di('red.descripcion'), valor: puerto?.descripcion ?? '', tipo: 'texto', max: 64, patron: /^[\x20-\x7e]{0,64}$/, ayuda: di('red.hasta64CaracteresSin') }
      : accion === 'vlan' ? { etiqueta: 'VLAN', valor: String(puerto?.vlan ?? sw.vlans[0] ?? ''), tipo: 'lista', opciones: sw.vlans.map(String) } : undefined,
    hacer: async (pin, confirmado, valor) => {
      let a: E['AccionEstado'];
      try {
        a = await curso.mandar(quien ? di('comun.accionEn', { accion: t.nombre, puerto: quien }) : t.nombre, pedir(api.POST('/acciones', { params: { header: { 'X-Pin': pin } }, body: { accion, puerto: puerto?.puerto ?? null, valor: accion === 'descripcion' || accion === 'vlan' ? valor : null, confirmado, ...deSw(clave) } })), true);
      } catch (f) { if (f instanceof Falla) ocupado(f); throw f; }
      curso.alFin(a.id, (x) => {
        if (x.fase === 'hecha' && accion === 'probar_cable') ui.resultado = { titulo: di('red.pruebaCable', { puerto: quien }), lineas: lineasCable(resultado(x), (x as { textos?: Parameters<typeof lineasCable>[1] }).textos) }; // da más que leer que la franja: se queda hasta cerrarla
        alDia();
      });
      curso.llega(a);
    },
  };
}
