// Una sola conexión SSE por pestaña, con reanudación. Oculta más de 20 s: se cierra; al volver pide lo que se perdió.
import { SvelteMap } from 'svelte/reactivity';
import { escuchar } from '#lib/api/sse';
import { EVENTOS } from '#gen/eventos';
import type { E } from '#lib/api/cliente';
import { refrescar } from './recurso.svelte';
import { listo, traducir } from '#lib/idioma/servidor';
import { curso } from './curso.svelte';
import { sesion } from './sesion.svelte';
import { llave } from '#lib/red/switches';
import { casaAhora } from './lecturas';
import { ui } from './ui.svelte';

export interface Datos {
  estado: { equipo: string; estado: E['Equipo']['estado']; desde: string };
  trafico: { cuando: string; switch?: string; puertos: { puerto: string; entradaBps: number; salidaBps: number }[] };
  wifi: E['EventoRed'];
  puerto: E['EventoRed'];
  inventario: { objeto: string; id: string; revision: number };
  accion: E['AccionEstado'];
  tarea: E['Tarea'];
  plan: E['PlanEstado'];
  programada: E['Programada'];
  bloqueoWifi: E['CambioBloqueoWifi'];
  resumen: E['Resumen'];
  bambu: E['Bambu'];
  internet: E['Internet'];
  fuente: E['Fuente'];
  latido: { cuando: string };
}
export type Tipo = (typeof EVENTOS)[number] & keyof Datos;

const LATIDO_PERDIDO = 40_000; // el contrato promete uno cada 15 s
const OCULTA = 20_000;

class Vivo {
  conectado = $state(false);
  resumen = $state.raw<E['Resumen'] | null>(null);
  internet = $state.raw<E['Internet'] | null>(null);
  bambu = $state.raw<E['Bambu'] | null>(null);
  /** puerto → última lectura */
  trafico = new SvelteMap<string, { entradaBps: number; salidaBps: number }>();
  /** equipo → último estado avisado */
  estados = new SvelteMap<string, E['Equipo']['estado']>();
  /** Since when, from the live change (audit F1): the list's estadoDesde belongs to the old reading. */
  desdes = new SvelteMap<string, string>();
  desdeDe(e: Pick<E['Equipo'], 'id' | 'estado' | 'estadoDesde'>): string | null {
    const d = this.desdes.get(e.id);
    if (d) return d;
    const s = this.estados.get(e.id);
    return s && s !== e.estado ? null : (e.estadoDesde ?? null); // changed without a date: unknown, never the old one
  }
  /** Cuántas veces se perdió el hilo: quien junta lo que llega lo vuelve a pedir */
  perdidas = $state(0);
  recientes = $state.raw<E['EventoRed'][]>([]);
  conexiones = 0;

  #oyentes = new Map<Tipo, Set<(d: never) => void>>();
  #ultimo: string | null = null;
  #corta: AbortController | null = null;
  #vigila: ReturnType<typeof setTimeout> | undefined;
  #reintenta: ReturnType<typeof setTimeout> | undefined;
  #oculta: ReturnType<typeof setTimeout> | undefined;
  #espera = 1000;
  #dijo429 = false;
  #activo = false;
  #huboOtra = false;
  #cola: Promise<void> | null = null;

  al<T extends Tipo>(tipo: T, f: (d: Datos[T]) => void) {
    const s = this.#oyentes.get(tipo) ?? new Set();
    this.#oyentes.set(tipo, s);
    s.add(f as (d: never) => void);
    return () => { s.delete(f as (d: never) => void); };
  }

  empezar() {
    if (this.#activo) return;
    this.#activo = true;
    document.addEventListener('visibilitychange', this.#visible);
    if (!document.hidden) void this.#abrir();
  }

  parar() {
    this.#activo = false;
    document.removeEventListener('visibilitychange', this.#visible);
    this.#cerrar();
    this.#ultimo = null;
    this.#huboOtra = false;
    this.#espera = 1000; // otra sesión empieza con la espera corta, no con la que dejó la anterior
    this.#dijo429 = false;
    this.resumen = this.internet = this.bambu = null;
    this.trafico.clear();
    this.estados.clear(); this.desdes.clear();
    this.recientes = [];
    curso.limpiar();
  }

  #cerrar() {
    clearTimeout(this.#vigila);
    clearTimeout(this.#reintenta);
    this.#corta?.abort();
    this.#corta = null;
    this.conectado = false;
  }

  #visible = () => {
    clearTimeout(this.#oculta);
    if (document.hidden) this.#oculta = setTimeout(() => this.#cerrar(), OCULTA);
    else if (!this.#corta) void this.#abrir();
  };

  #latio() {
    clearTimeout(this.#vigila);
    this.#vigila = setTimeout(() => { this.#cerrar(); void this.#abrir(); }, LATIDO_PERDIDO);
  }

  async #abrir() {
    if (this.#corta || !this.#activo) return;
    const corta = (this.#corta = new AbortController());
    this.conexiones++;
    await listo();
    this.#latio(); // también vigila una conexión que nunca contesta
    let abierta = 0;
    try {
      await escuchar('/api/v1/eventos', this.#ultimo, corta.signal, () => {
        this.conectado = true;
        abierta = Date.now();
        this.#latio();
        if (this.#huboOtra && !this.#ultimo) this.#deNuevo(); // sin id no hay desde dónde reanudar
        this.#huboOtra = true;
        void casaAhora().then((r) => curso.resumen(r)).catch(() => {}); // quien llega a media acción
      }, (m) => {
        this.#latio();
        if (m.id) this.#ultimo = m.id;
        this.#reparte(m.evento, m.datos);
      });
    } catch (f) {
      const x = f as { estado?: number; mensaje?: string | null };
      if (x.estado === 401) return sesion.perder();
      if (x.estado === 429 && x.mensaje && !this.#dijo429) { this.#dijo429 = true; ui.avisar(x.mensaje, true); } // una vez, no en cada reintento
    }
    if (abierta && Date.now() - abierta > 30_000) { this.#espera = 1000; this.#dijo429 = false; } // solo una conexión que duró vuelve a la espera corta
    if (corta.signal.aborted) return;
    this.#cerrar();
    if (document.hidden || !this.#activo) return;
    this.#reintenta = setTimeout(() => void this.#abrir(), this.#espera);
    this.#espera = Math.min(30_000, this.#espera * 2);
  }

  /** Cambió el idioma: lo que llegó en el anterior se vuelve a pedir. */
  otroIdioma() { if (this.#activo) this.#deNuevo(); }

  /** No se sabe qué se perdió: se olvida lo que llegó en vivo y se vuelve a pedir lo que se está viendo. */
  #deNuevo() {
    this.resumen = this.internet = this.bambu = null;
    this.trafico.clear();
    this.estados.clear(); this.desdes.clear();
    this.recientes = [];
    this.perdidas++;
    refrescar(null);
  }

  #reparte(evento: string, texto: string) {
    if (!(EVENTOS as readonly string[]).includes(evento)) return;
    const va = () => {
      if (!this.#activo) return;
      let d: never;
      try { d = traducir(JSON.parse(texto)) as never; } catch { return; }
      this.aplicar(evento as Tipo, d);
    };
    // El motivo de una falla está en el catálogo de errores: se espera (poco), y lo que llegue mientras, detrás y en su orden.
    const falla = (evento === 'accion' || evento === 'tarea' || evento === 'plan' || evento === 'bloqueoWifi') && texto.includes('"fallo"');
    if (!this.#cola && !falla) return va();
    const c = (this.#cola ?? Promise.resolve()).then(() => (falla ? Promise.race([listo(true), new Promise((ok) => setTimeout(ok, 3000))]) : undefined)).then(va).finally(() => { if (this.#cola === c) this.#cola = null; });
    this.#cola = c;
  }

  aplicar<T extends Tipo>(tipo: T, d: Datos[T]) {
    switch (tipo) {
      case 'resumen': {
        const r = d as E['Resumen'];
        this.resumen = r;
        curso.resumen(r);
        this.internet = r.internet;
        for (const e of r.equipos) this.estados.set(e.id, e.estado);
        break;
      }
      case 'internet': { const antes = this.internet?.enLinea; this.internet = d as E['Internet']; if (antes !== this.internet.enLinea) refrescar('salud'); break; }
      case 'bambu': this.bambu = d as E['Bambu']; break;
      case 'estado': { const e = d as Datos['estado']; this.estados.set(e.equipo, e.estado); this.desdes.set(e.equipo, e.desde); refrescar('salud'); break; }
      case 'trafico': { const t = d as Datos['trafico']; for (const p of t.puertos) this.trafico.set(llave(p.puerto, t.switch), p); break; }
      case 'wifi': {
        const e = d as E['EventoRed'];
        this.recientes = [e, ...this.recientes].slice(0, 30);
        refrescar('wifi');
        break;
      }
      case 'puerto': {
        const e = d as E['EventoRed'];
        this.recientes = [e, ...this.recientes].slice(0, 30);
        this.trafico.delete(llave(e.objeto, e.switch)); // su última lectura ya no vale
        refrescar('switch');
        break;
      }
      case 'inventario': { const o = (d as Datos['inventario']).objeto; if (o === 'todo') this.#deNuevo(); else refrescar(o === 'auditoria' || o === 'linea' || o === 'panel' || o === 'bloqueos' ? o : 'inventario'); break; }
      case 'accion': { const a = d as E['AccionEstado']; curso.llega(a); if (a.fase !== 'en_curso') refrescar('switch'); break; }
      case 'tarea': { const t = d as E['Tarea']; curso.llega(t); if (t.fase === 'hecha' && t.tarea === 'respaldo') refrescar('respaldos'); break; }
      case 'plan': { const x = d as E['PlanEstado']; curso.llega(x); refrescar('planes'); if (x.fase !== 'en_curso') refrescar('switch'); break; }
      case 'bloqueoWifi': { const x = d as E['CambioBloqueoWifi']; curso.llega(x); if (x.fase !== 'en_curso') refrescar('bloqueos'); break; }
      case 'programada': refrescar('programadas'); break;
      case 'latido': curso.desfase = Date.parse((d as Datos['latido']).cuando) - Date.now(); break;
      case 'fuente': refrescar('fuentes'); if ((d as E['Fuente']).id === 'bambu') { this.bambu = null; refrescar('bambu'); } break; // rechazada o de vuelta: no llega otro evento `bambu`
    }
    for (const f of this.#oyentes.get(tipo) ?? []) f(d as never);
  }
}

export const vivo = new Vivo();
