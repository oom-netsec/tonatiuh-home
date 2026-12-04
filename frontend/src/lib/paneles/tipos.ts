// Las piezas de un panel (contrato 1.8). Lista cerrada.
import { di } from '#lib/idioma/idioma.svelte';
import type { E } from '#lib/api/cliente';

export type Pieza = E['Pieza'];
export type Tipo = Pieza['tipo'];
export const TIPO: Record<Tipo, { nombre: () => string; icono: string; ancho: number; alto: number }> = {
  camaras: { nombre: () => di('paneles.camaras'), icono: 'camaras', ancho: 2, alto: 2 }, plano: { nombre: () => di('paneles.plano'), icono: 'casa', ancho: 2, alto: 3 }, presencia: { nombre: () => di('paneles.presencia'), icono: 'usuario', ancho: 1, alto: 1 },
  internet: { nombre: () => di('paneles.internet'), icono: 'internet', ancho: 1, alto: 1 }, estados: { nombre: () => di('paneles.estados'), icono: 'equipos', ancho: 1, alto: 2 }, cifra: { nombre: () => di('paneles.cifra'), icono: 'operacion', ancho: 1, alto: 1 },
  grafica: { nombre: () => di('paneles.grafica'), icono: 'operacion', ancho: 2, alto: 2 }, puerto: { nombre: () => di('paneles.puerto'), icono: 'switch', ancho: 1, alto: 1 }, impresion: { nombre: () => di('paneles.impresion'), icono: 'impresora3d', ancho: 1, alto: 1 }, atender: { nombre: () => di('paneles.atender'), icono: 'aviso', ancho: 1, alto: 2 },
};
export const TIPOS = Object.keys(TIPO) as Tipo[];
export const nombrePieza = (p: Pieza) => p.titulo || (Object.hasOwn(TIPO, p.tipo) ? TIPO[p.tipo].nombre() : p.tipo);
/** Nueva, con lo que su tipo pide para guardarse. */
export function nueva(tipo: Tipo): Pieza {
  const { ancho, alto } = TIPO[tipo], p: Pieza = { id: crypto.randomUUID().slice(0, 8), tipo, ancho, alto, titulo: null };
  if (tipo === 'camaras') p.camaras = [];
  if (tipo === 'grafica') p.horas = 24;
  return p;
}
/** Le falta algo para poder guardarse. */
export const incompleta = (p: Pieza) => (p.tipo === 'camaras' && !p.camaras?.length) || ((p.tipo === 'cifra' || p.tipo === 'grafica') && !p.metrica) || (p.tipo === 'puerto' && !p.puerto);
export const ICONO_ESCENA: Record<E['Escena']['icono'], () => string> = { luna: () => di('paneles.iLuna'), sol: () => di('paneles.iSol'), salir: () => di('paneles.iSalir'), llegar: () => di('paneles.iLlegar'), cine: () => di('paneles.iCine'), comida: () => di('paneles.iComida'), trabajo: () => di('paneles.iTrabajo'), alerta: () => di('paneles.iAlerta') };
