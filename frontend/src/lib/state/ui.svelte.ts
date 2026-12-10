import { tr } from '#lib/language/language.svelte';
import { Failure } from '#lib/api/client';

export interface Warning { id: number; text: string; badStreams: boolean }
export interface AsksPin {
  title: string;
  text: string;
  button: string;
  danger?: boolean;
  /** Si hay algo que se cae: hay que marcar «Entiendo». También lo pide el servidor con 428. */
  warning?: string | null;
  field?: { label: string; value: string; type: 'text' | 'list'; options?: string[]; max?: number; pattern?: RegExp; help?: string };
  /** Por qué ahora no se puede; mientras lo haya, no se envía y lo escrito se queda. */
  block?: () => string | null;
  run: (pin: string, confirmed: boolean, value: string) => Promise<void>;
}
export interface Confirms { title: string; text: string; button: string; danger?: boolean;
  /** Hay que escribirlo igual para poder aceptar; llega a `hacer` */
  write?: string;
  run: (written: string) => Promise<void> | void }

class Ui {
  notices = $state.raw<Warning[]>([]);
  pin = $state.raw<AsksPin | null>(null);
  confirms = $state.raw<Confirms | null>(null);
  /** Un resultado largo: se queda en pantalla hasta cerrarlo */
  result = $state.raw<{ title: string; lines: { text: string; ok: boolean }[] } | null>(null);
  palette = $state(false);
  /** La ficha Wi-Fi de una MAC: se abre desde el mapa, Equipos o Wi-Fi. */
  wifiClientDetail = $state.raw<{ mac: string; name: string | null } | null>(null);
  #n = 0;

  notify(text: string, badStreams = false) {
    const id = ++this.#n;
    this.notices = [...this.notices.slice(-2), { id, text, badStreams }];
    setTimeout(() => this.remove(id), Math.max(5000, text.length * 110));
  }

  remove(id: number) { this.notices = this.notices.filter((a) => a.id !== id); }

  failed(f: unknown) { this.notify(f instanceof Failure ? f.message : tr('common.somethingWentWrong2'), true); }

  /** Ejecuta y avisa si sale mal. Devuelve si salió bien. */
  async attempt(f: () => Promise<unknown>, ok?: string) {
    try { await f(); if (ok) this.notify(ok); return true; } catch (x) { this.failed(x); return false; }
  }
}

export const ui = new Ui();
