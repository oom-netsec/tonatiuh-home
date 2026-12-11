import { tr } from '#lib/language/language.svelte';
import { Failure } from '#lib/api/client';

export interface Warning { id: number; text: string; badStreams: boolean }
export interface AsksPin {
  title: string;
  text: string;
  button: string;
  danger?: boolean;
  /** If something will go down: «I understand» must be ticked. The server also asks for it with 428. */
  warning?: string | null;
  field?: { label: string; value: string; type: 'text' | 'list'; options?: string[]; max?: number; pattern?: RegExp; help?: string };
  /** Why it can't be done now; while set, nothing is sent and what was typed stays. */
  block?: () => string | null;
  run: (pin: string, confirmed: boolean, value: string) => Promise<void>;
}
export interface Confirms { title: string; text: string; button: string; danger?: boolean;
  /** Must be typed exactly to accept; passed to `run` */
  write?: string;
  run: (written: string) => Promise<void> | void }

class Ui {
  notices = $state.raw<Warning[]>([]);
  pin = $state.raw<AsksPin | null>(null);
  confirms = $state.raw<Confirms | null>(null);
  /** A long result: stays on screen until closed */
  result = $state.raw<{ title: string; lines: { text: string; ok: boolean }[] } | null>(null);
  palette = $state(false);
  /** A MAC's Wi-Fi card: opened from the map, Devices or Wi-Fi. */
  wifiClientDetail = $state.raw<{ mac: string; name: string | null } | null>(null);
  #n = 0;

  notify(text: string, badStreams = false) {
    const id = ++this.#n;
    this.notices = [...this.notices.slice(-2), { id, text, badStreams }];
    setTimeout(() => this.remove(id), Math.max(5000, text.length * 110));
  }

  remove(id: number) { this.notices = this.notices.filter((a) => a.id !== id); }

  failed(f: unknown) { this.notify(f instanceof Failure ? f.message : tr('common.somethingWentWrong2'), true); }

  /** Runs it and reports if it goes wrong. Returns whether it went well. */
  async attempt(f: () => Promise<unknown>, ok?: string) {
    try { await f(); if (ok) this.notify(ok); return true; } catch (x) { this.failed(x); return false; }
  }
}

export const ui = new Ui();
