import { di } from '#lib/idioma/idioma.svelte';
import { Falla } from '#lib/api/cliente';

export interface Aviso { id: number; texto: string; mal: boolean }
export interface PidePin {
  titulo: string;
  texto: string;
  boton: string;
  peligro?: boolean;
  /** Si hay algo que se cae: hay que marcar «Entiendo». También lo pide el servidor con 428. */
  aviso?: string | null;
  campo?: { etiqueta: string; valor: string; tipo: 'texto' | 'lista'; opciones?: string[]; max?: number; patron?: RegExp; ayuda?: string };
  /** Por qué ahora no se puede; mientras lo haya, no se envía y lo escrito se queda. */
  bloqueo?: () => string | null;
  hacer: (pin: string, confirmado: boolean, valor: string) => Promise<void>;
}
export interface Confirma { titulo: string; texto: string; boton: string; peligro?: boolean;
  /** Hay que escribirlo igual para poder aceptar; llega a `hacer` */
  escribir?: string;
  hacer: (escrito: string) => Promise<void> | void }

class Ui {
  avisos = $state.raw<Aviso[]>([]);
  pin = $state.raw<PidePin | null>(null);
  confirma = $state.raw<Confirma | null>(null);
  /** Un resultado largo: se queda en pantalla hasta cerrarlo */
  resultado = $state.raw<{ titulo: string; lineas: { texto: string; ok: boolean }[] } | null>(null);
  paleta = $state(false);
  /** La ficha Wi-Fi de una MAC (1.17): se abre desde el mapa, Equipos o Wi-Fi. */
  fichaWifi = $state.raw<{ mac: string; nombre: string | null } | null>(null);
  #n = 0;

  avisar(texto: string, mal = false) {
    const id = ++this.#n;
    this.avisos = [...this.avisos.slice(-2), { id, texto, mal }];
    setTimeout(() => this.quitar(id), Math.max(5000, texto.length * 110));
  }

  quitar(id: number) { this.avisos = this.avisos.filter((a) => a.id !== id); }

  fallo(f: unknown) { this.avisar(f instanceof Falla ? f.message : di('comun.algoFallo2'), true); }

  /** Ejecuta y avisa si sale mal. Devuelve si salió bien. */
  async intentar(f: () => Promise<unknown>, bien?: string) {
    try { await f(); if (bien) this.avisar(bien); return true; } catch (x) { this.fallo(x); return false; }
  }
}

export const ui = new Ui();
