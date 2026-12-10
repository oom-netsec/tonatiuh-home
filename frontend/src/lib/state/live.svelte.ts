// Una sola conexión SSE por pestaña, con reanudación. Oculta más de 20 s: se cierra; al volver pide lo que se perdió.
import { SvelteMap } from 'svelte/reactivity';
import { listen } from '#lib/api/sse';
import { EVENTS } from '#gen/events';
import type { E } from '#lib/api/client';
import { refresh } from './resource.svelte';
import { ready, translate } from '#lib/language/serverTexts';
import { progress } from './progress.svelte';
import { session } from './session.svelte';
import { key } from '#lib/network/switches';
import { homeNow } from './readings';
import { ui } from './ui.svelte';

export interface Data {
  state: { device: string; state: E['Device']['state']; since: string };
  traffic: { when: string; switch?: string; ports: { port: string; inBps: number; outBps: number }[] };
  wifi: E['NetworkEvent'];
  port: E['NetworkEvent'];
  inventory: { object: string; id: string; revision: number };
  action: E['ActionState'];
  task: E['Task'];
  plan: E['PlanState'];
  scheduledChange: E['ScheduledChange'];
  wifiBlock: E['WifiBlockChange'];
  summary: E['Summary'];
  bambu: E['Bambu'];
  internet: E['Internet'];
  source: E['Source'];
  heartbeat: { when: string };
}
export type Type = (typeof EVENTS)[number] & keyof Data;

const LOST_HEARTBEAT = 40_000; // el contrato promete uno cada 15 s
const HIDDEN = 20_000;

/** A failed action, task, plan or Wi-Fi block carries its reason in the error catalog: its event waits for it (a little). */
export const waitsForErrors = (event: string, text: string) => ['action', 'task', 'plan', 'wifiBlock'].includes(event) && text.includes('"failed"');

class Live {
  connected = $state(false);
  summary = $state.raw<E['Summary'] | null>(null);
  internet = $state.raw<E['Internet'] | null>(null);
  bambu = $state.raw<E['Bambu'] | null>(null);
  /** puerto → última lectura */
  traffic = new SvelteMap<string, { inBps: number; outBps: number }>();
  /** equipo → último estado avisado */
  states = new SvelteMap<string, E['Device']['state']>();
  /** Since when, from the live change (audit F1): the list's estadoDesde belongs to the old reading. */
  sinces = new SvelteMap<string, string>();
  sinceOf(e: Pick<E['Device'], 'id' | 'state' | 'stateSince'>): string | null {
    const d = this.sinces.get(e.id);
    if (d) return d;
    const s = this.states.get(e.id);
    return s && s !== e.state ? null : (e.stateSince ?? null); // changed without a date: unknown, never the old one
  }
  /** Cuántas veces se perdió el hilo: quien junta lo que llega lo vuelve a pedir */
  lost = $state(0);
  recent = $state.raw<E['NetworkEvent'][]>([]);
  connections = 0;

  #listeners = new Map<Type, Set<(d: never) => void>>();
  #last: string | null = null;
  #cuts: AbortController | null = null;
  #monitors: ReturnType<typeof setTimeout> | undefined;
  #retries: ReturnType<typeof setTimeout> | undefined;
  #hidden: ReturnType<typeof setTimeout> | undefined;
  #wait = 1000;
  #said429 = false;
  #active = false;
  #otherWas = false;
  #queue: Promise<void> | null = null;

  al<T extends Type>(type: T, f: (d: Data[T]) => void) {
    const s = this.#listeners.get(type) ?? new Set();
    this.#listeners.set(type, s);
    s.add(f as (d: never) => void);
    return () => { s.delete(f as (d: never) => void); };
  }

  begin() {
    if (this.#active) return;
    this.#active = true;
    document.addEventListener('visibilitychange', this.#visible);
    if (!document.hidden) void this.#open();
  }

  stop() {
    this.#active = false;
    document.removeEventListener('visibilitychange', this.#visible);
    this.#close();
    this.#last = null;
    this.#otherWas = false;
    this.#wait = 1000; // otra sesión empieza con la espera corta, no con la que dejó la anterior
    this.#said429 = false;
    this.summary = this.internet = this.bambu = null;
    this.traffic.clear();
    this.states.clear(); this.sinces.clear();
    this.recent = [];
    progress.clean();
  }

  #close() {
    clearTimeout(this.#monitors);
    clearTimeout(this.#retries);
    this.#cuts?.abort();
    this.#cuts = null;
    this.connected = false;
  }

  #visible = () => {
    clearTimeout(this.#hidden);
    if (document.hidden) this.#hidden = setTimeout(() => this.#close(), HIDDEN);
    else if (!this.#cuts) void this.#open();
  };

  #beat() {
    clearTimeout(this.#monitors);
    this.#monitors = setTimeout(() => { this.#close(); void this.#open(); }, LOST_HEARTBEAT);
  }

  async #open() {
    if (this.#cuts || !this.#active) return;
    const cuts = (this.#cuts = new AbortController());
    this.connections++;
    await ready();
    this.#beat(); // también vigila una conexión que nunca contesta
    let isOpen = 0;
    try {
      await listen('/api/v1/events', this.#last, cuts.signal, () => {
        this.connected = true;
        isOpen = Date.now();
        this.#beat();
        if (this.#otherWas && !this.#last) this.#fromNew(); // sin id no hay desde dónde reanudar
        this.#otherWas = true;
        void homeNow().then((r) => progress.summary(r)).catch(() => {}); // quien llega a media acción
      }, (m) => {
        this.#beat();
        if (m.id) this.#last = m.id;
        this.#spreads(m.event, m.data);
      });
    } catch (f) {
      const x = f as { state?: number; message?: string | null };
      if (x.state === 401) return session.lose();
      if (x.state === 429 && x.message && !this.#said429) { this.#said429 = true; ui.notify(x.message, true); } // una vez, no en cada reintento
    }
    if (isOpen && Date.now() - isOpen > 30_000) { this.#wait = 1000; this.#said429 = false; } // solo una conexión que duró vuelve a la espera corta
    if (cuts.signal.aborted) return;
    this.#close();
    if (document.hidden || !this.#active) return;
    this.#retries = setTimeout(() => void this.#open(), this.#wait);
    this.#wait = Math.min(30_000, this.#wait * 2);
  }

  /** Cambió el idioma: lo que llegó en el anterior se vuelve a pedir. */
  otherLanguage() { if (this.#active) this.#fromNew(); }

  /** No se sabe qué se perdió: se olvida lo que llegó en vivo y se vuelve a pedir lo que se está viendo. */
  #fromNew() {
    this.summary = this.internet = this.bambu = null;
    this.traffic.clear();
    this.states.clear(); this.sinces.clear();
    this.recent = [];
    this.lost++;
    refresh(null);
  }

  #spreads(event: string, text: string) {
    if (!(EVENTS as readonly string[]).includes(event)) return;
    const goes = () => {
      if (!this.#active) return;
      let d: never;
      try { d = translate(JSON.parse(text)) as never; } catch { return; }
      this.apply(event as Type, d);
    };
    // El motivo de una falla está en el catálogo de errores: se espera (poco), y lo que llegue mientras, detrás y en su orden.
    const failure = waitsForErrors(event, text);
    if (!this.#queue && !failure) return goes();
    const c = (this.#queue ?? Promise.resolve()).then(() => (failure ? Promise.race([ready(true), new Promise((ok) => setTimeout(ok, 3000))]) : undefined)).then(goes).finally(() => { if (this.#queue === c) this.#queue = null; });
    this.#queue = c;
  }

  apply<T extends Type>(type: T, d: Data[T]) {
    switch (type) {
      case 'summary': {
        const r = d as E['Summary'];
        this.summary = r;
        progress.summary(r);
        this.internet = r.internet;
        for (const e of r.devices) this.states.set(e.id, e.state);
        break;
      }
      case 'internet': { const before = this.internet?.online; this.internet = d as E['Internet']; if (before !== this.internet.online) refresh('health'); break; }
      case 'bambu': this.bambu = d as E['Bambu']; break;
      case 'state': { const e = d as Data['state']; this.states.set(e.device, e.state); this.sinces.set(e.device, e.since); refresh('health'); break; }
      case 'traffic': { const t = d as Data['traffic']; for (const p of t.ports) this.traffic.set(key(p.port, t.switch), p); break; }
      case 'wifi': {
        const e = d as E['NetworkEvent'];
        this.recent = [e, ...this.recent].slice(0, 30);
        refresh('wifi');
        break;
      }
      case 'port': {
        const e = d as E['NetworkEvent'];
        this.recent = [e, ...this.recent].slice(0, 30);
        this.traffic.delete(key(e.object, e.switch)); // su última lectura ya no vale
        refresh('switch');
        break;
      }
      case 'inventory': { const or = (d as Data['inventory']).object; if (or === 'all') this.#fromNew(); else refresh(or === 'audit' || or === 'line' || or === 'panel' || or === 'blocks' ? or : 'inventory'); break; }
      case 'action': { const a = d as E['ActionState']; progress.arrives(a); if (a.phase !== 'in_progress') refresh('switch'); break; }
      case 'task': { const t = d as E['Task']; progress.arrives(t); if (t.phase === 'done' && t.task === 'backup') refresh('backups'); break; }
      case 'plan': { const x = d as E['PlanState']; progress.arrives(x); refresh('plans'); if (x.phase !== 'in_progress') refresh('switch'); break; }
      case 'wifiBlock': { const x = d as E['WifiBlockChange']; progress.arrives(x); if (x.phase !== 'in_progress') refresh('blocks'); break; }
      case 'scheduledChange': refresh('scheduledChanges'); break;
      case 'heartbeat': progress.offset = Date.parse((d as Data['heartbeat']).when) - Date.now(); break;
      case 'source': refresh('sources'); if ((d as E['Source']).id === 'bambu') { this.bambu = null; refresh('bambu'); } break; // rechazada o de vuelta: no llega otro evento `bambu`
    }
    for (const f of this.#listeners.get(type) ?? []) f(d as never);
  }
}

export const live = new Live();
