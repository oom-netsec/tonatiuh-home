// Lo que se le mandó a un equipo: en progreso → completado o falló, en todas las pantallas (contrato 1.6).
// Del switch corre una acción a la vez; las tareas (respaldo, lectura en vivo, luz) van aparte y no bloquean a nadie.
import { di } from '#lib/idioma/idioma.svelte';
import { api, pedir, type E } from '#lib/api/cliente';

type Accion = E['AccionEstado'];
type Tarea = E['Tarea'];
type Plan = E['PlanEstado'];
type Bloqueo = E['CambioBloqueoWifi'];
type Cosa = Accion | Tarea | Plan | Bloqueo;
/** `perdida`: no se supo cómo terminó; si su final llega, manda. */
export interface Fila { id: string; cosa: Cosa; desde: number; lleva: number; tardo: number; perdida?: boolean }
interface Mando { nombre: string; accion: boolean; desde: number }
export const ACCION: Record<Accion['accion'], string> = { get apagar() { return di('comun.apagar'); }, get prender() { return di('comun.prender'); }, get bounce() { return di('comun.reiniciarEnlace'); }, get descripcion() { return di('comun.descripcion'); }, vlan: 'VLAN', get poe_apagar() { return di('comun.cortarPoe'); }, get poe_prender() { return di('comun.darPoe'); }, get poe_reiniciar() { return di('comun.reiniciarPoe'); }, get probar_cable() { return di('comun.probarCable'); }, get guardar() { return di('comun.guardarSwitch'); } };
export const PASO: Record<NonNullable<Accion['paso']>, () => string> = { apagando: () => di('comun.pasoApagando'), esperando: () => di('comun.pasoEsperando'), prendiendo: () => di('comun.pasoPrendiendo'), esperando_enlace: () => di('comun.pasoEsperandoEnlace'), midiendo: () => di('comun.pasoMidiendo'), leyendo: () => di('comun.pasoLeyendo'), guardando: () => di('comun.pasoGuardando') };
const TAREA: Record<Tarea['tarea'], (nombre: string) => string> = { respaldo: (nombre) => di('comun.tareaRespaldo', { nombre }), leer_config: (nombre) => di('comun.tareaLeer', { nombre }), luz: (nombre) => di('comun.tareaLuz', { nombre }) };
const TOPE = 300; // el ejecutor la corta a los 4 min: pasado esto, nadie avisó y no se bloquea a nadie más
const TOPE_PLAN = 900; // espera hasta 5 min y, si el switch calla, insiste en regresar otros 5
const SE_LEE = 1500, SE_QUEDA = 6000, PARED = 30_000, VIEJA = 60_000, NUEVA = 5000, FILAS = 4;

export const PLANTILLA: Record<Plan['plantilla'], () => string> = { ap: () => di('comun.plantilla_ap'), pc: () => di('comun.plantilla_pc') };
export const PASO_PLAN: Record<NonNullable<Plan['paso']>, () => string> = { aplicando: () => di('comun.pasoAplicando'), esperando_enlace: () => di('comun.pasoEsperandoEnlace'), esperando_vecino: () => di('comun.pasoEsperandoVecino'), deshaciendo: () => di('comun.pasoDeshaciendo'), prendiendo: () => di('comun.pasoPrendiendo') };
export const esBloqueo = (c: Cosa): c is Bloqueo => 'mac' in c;
export const esAccion = (c: Cosa): c is Accion => 'accion' in c && !esBloqueo(c);
export const esPlan = (c: Cosa): c is Plan => 'plantilla' in c;
const PASO_BLOQUEO: Record<NonNullable<Bloqueo['paso']>, () => string> = { conectando: () => di('comun.pasoConectando'), escribiendo: () => di('comun.pasoEscribiendo'), sacando: () => di('comun.pasoSacando'), leyendo: () => di('comun.pasoLeyendo') };
/** Ocupa el switch: mientras corre no se manda otra. */
export const ocupa = (c: Cosa) => esAccion(c) || esPlan(c);
export const pasoDe = (c: Cosa) => { const p = c.paso, m = (esPlan(c) ? PASO_PLAN : esBloqueo(c) ? PASO_BLOQUEO : PASO) as Record<string, () => string>; return p && Object.hasOwn(m, p) ? m[p]!() : ''; }; // uno que aún no se conoce no se enseña
export const nombrar = (c: Cosa) => (esPlan(c) ? di('comun.accionEn', { accion: PLANTILLA[c.plantilla](), puerto: c.puerto }) : esBloqueo(c) ? di(c.accion === 'bloquear' ? 'comun.bloquearWifi' : 'comun.desbloquearWifi', { nombre: c.nombre ?? c.mac }) : !esAccion(c) ? TAREA[c.tarea](c.nombre) : c.puerto ? di('comun.accionEn', { accion: ACCION[c.accion], puerto: c.puerto }) : ACCION[c.accion]);
/** Qué quedó. Quien la hizo lo dice en `detalle`; si no, lo que leyó antes y después. */
export const resultado = (x: Cosa) => x.detalle || (esPlan(x) || esBloqueo(x) ? di(x.fase === 'hecha' ? 'comun.hecho' : 'comun.sinMotivo') : x.fase === 'fallo' ? di('comun.sinMotivo') : x.antes !== null && x.despues !== null && x.antes !== x.despues ? `${x.antes || di('comun.vacia')} → ${x.despues || di('comun.vacia')}` : (x.despues ?? di('comun.hecho')));
const tope = (c: Cosa) => (esPlan(c) ? TOPE_PLAN : TOPE);

class Curso {
  filas = $state.raw<Fila[]>([]);
  /** Lo que se mandó aquí y el servidor aún no contesta. */
  #mandados = $state.raw<Mando[]>([]);
  /** En la pared nadie cierra nada: lo que falló también se quita solo. */
  pared = false;
  /** Reloj del servidor menos el de aquí, en ms: puede ir distinto. Lo dice cada latido. */
  desfase = 0;
  #reloj: ReturnType<typeof setInterval> | undefined;
  #plazos = new Set<ReturnType<typeof setTimeout>>();
  #acabadas: Cosa[] = [];
  #fallas: string[] = [];
  #alFin = new Map<string, (x: Accion) => void>();

  corren = $derived(this.filas.filter((f) => f.cosa.fase === 'en_curso'));
  actual = $derived(this.corren.find((f) => ocupa(f.cosa))?.cosa ?? null);
  nombre = $derived(this.actual ? nombrar(this.actual) : (this.#mandados.find((m) => m.accion)?.nombre ?? null));
  /** Lo que se mandó y aún no se ve correr. */
  mandando = $derived(this.#mandados.filter((m) => !this.filas.some((f) => f.desde >= m.desde && nombrar(f.cosa) === m.nombre)).map((m) => m.nombre));
  /** Por qué no se puede pedir otra; nulo si sí se puede. */
  motivo = $derived(this.nombre && di('comun.esperaTermine', { nombre: this.nombre }));

  #ahora = () => Date.now() + this.desfase;
  #lleva = (c: Cosa) => Math.min(tope(c) + 1, Math.max(0, Math.floor((this.#ahora() - Date.parse(c.inicio)) / 1000)));
  #luego(ms: number, f: () => void) { const t = setTimeout(() => { this.#plazos.delete(t); f(); }, ms); this.#plazos.add(t); }

  /** Algo se manda desde aquí: se dice hasta que empiece o hasta que conteste. */
  async mandar<T>(nombre: string, que: Promise<T>, accion = false): Promise<T> {
    const m = { nombre, accion, desde: Date.now() };
    this.#mandados = [...this.#mandados, m];
    try { return await que; } finally { this.#mandados = this.#mandados.filter((x) => x !== m); }
  }

  #acabo = (id: string) => this.#acabadas.find((x) => x.id === id);

  /** Llegó algo de ella: por evento, por el resumen o porque se preguntó. */
  llega(x: Cosa) {
    if (esPlan(x) && x.cerrado) return this.quitar(x.id); // se dio por bueno: ya no pide atención, en ninguna pantalla
    const acabada = this.#acabo(x.id);
    // Un plan vuelve a correr con su mismo id y otro inicio: prender y deshacer van después de aplicar.
    if (acabada && (!esPlan(x) || x.inicio === acabada.inicio)) return;
    if (acabada) this.#acabadas = this.#acabadas.filter((y) => y !== acabada);
    if (x.fase !== 'en_curso') return this.#termina(x);
    let hay = this.filas.find((f) => f.id === x.id);
    if (hay && acabada) { this.quitar(x.id); hay = undefined; }
    if (hay?.perdida && hay.lleva > tope(hay.cosa)) return; // pasó del tope: solo se le cree su final
    if (hay) this.#cambia(x.id, (f) => ({ ...f, perdida: false, cosa: { ...f.cosa, ...x, paso: x.paso ?? f.cosa.paso, duraS: x.duraS ?? f.cosa.duraS, quien: x.quien ?? f.cosa.quien } as Cosa }));
    else this.#pon({ id: x.id, cosa: x, desde: Date.now(), lleva: this.#lleva(x), tardo: 0 });
    this.#reloj ??= setInterval(() => this.#tic(), 1000);
  }

  /** Lo que corre según el servidor: manda sobre lo que se creía. */
  resumen(r: E['Resumen']) {
    if (r.accion) this.llega(r.accion);
    if (r.plan) this.llega(r.plan);
    for (const t of r.tareas ?? []) this.llega(t);
    for (const f of this.corren) {
      if (Date.now() - f.desde < NUEVA) continue; // empezó después de armarse ese resumen
      if (esBloqueo(f.cosa)) this.#pregunta(f); else if (ocupa(f.cosa)) { if (r.accion?.id !== f.id && r.plan?.id !== f.id) this.#pregunta(f); } else if (r.tareas && !r.tareas.some((t) => t.id === f.id)) this.#luego(1000, () => this.#perdida(f.id)); // su final puede venir pegado
    }
  }

  /** Cuando termine esta, en esta pantalla (el resultado largo de un cable). */
  alFin(id: string, f: (x: Accion) => void) {
    const x = this.#acabo(id);
    if (x && esAccion(x)) f(x); else this.#alFin.set(id, f); // su final pudo llegar antes que la respuesta
  }

  /** Esa falla ya la dice la franja: no se repite en un aviso. */
  yaDijo = (detalle: string) => this.#fallas.includes(detalle);

  quitar(id: string) { this.filas = this.filas.filter((f) => f.id !== id); }

  limpiar() {
    clearInterval(this.#reloj);
    this.#reloj = undefined;
    for (const t of this.#plazos) clearTimeout(t);
    this.#plazos.clear();
    this.#alFin.clear();
    this.#fallas = [];
    this.filas = [];
    this.#mandados = [];
  }

  #cambia(id: string, f: (x: Fila) => Fila) { this.filas = this.filas.map((x) => (x.id === id ? f(x) : x)); }
  #pon(f: Fila) {
    const sobran = this.filas.length + 1 - FILAS, viejas = this.filas.filter((x) => x.cosa.fase !== 'en_curso').slice(0, Math.max(0, sobran));
    this.filas = [...this.filas.filter((x) => !viejas.includes(x)), f];
  }

  #termina(x: Cosa) {
    this.#acabadas = [...this.#acabadas.slice(-49), x];
    const f = this.filas.find((y) => y.id === x.id), fin = x.fin ? Date.parse(x.fin) : this.#ahora();
    if (esAccion(x)) { this.#alFin.get(x.id)?.(x); this.#alFin.delete(x.id); }
    if (!f && this.#ahora() - fin > VIEJA) return; // llegó al reanudar: ya no es noticia
    if (x.fase === 'fallo') this.#fallas = [...this.#fallas.slice(-4), x.detalle];
    const tardo = Math.max(1, Math.round((fin - Date.parse(x.inicio)) / 1000));
    const ya = () => {
      if (f && this.#acabo(x.id) !== x) return; // se volvió a correr mientras tanto
      if (f) this.#cambia(x.id, (y) => ({ ...y, cosa: x, tardo, perdida: false })); else this.#pon({ id: x.id, cosa: x, desde: Date.now(), lleva: 0, tardo });
      if (x.fase === 'hecha' || this.pared) this.#luego(x.fase === 'hecha' ? SE_QUEDA : PARED, () => this.quitar(x.id));
    };
    // Una de un segundo se alcanza a leer.
    const falta = f ? SE_LEE - (Date.now() - f.desde) : 0;
    if (falta > 0) this.#luego(falta, ya); else ya();
  }

  #perdida(id: string) {
    const f = this.corren.find((x) => x.id === id);
    if (!f || this.#acabo(id)) return;
    this.#cambia(id, (y) => ({ ...y, perdida: true, tardo: Math.max(1, this.#lleva(y.cosa)), cosa: { ...y.cosa, fase: 'fallo', detalle: di('comun.sinFinal') } as Cosa }));
    if (this.pared) this.#luego(PARED, () => { if (this.filas.some((x) => x.id === id && x.perdida)) this.quitar(id); });
  }

  #tic() {
    if (!this.corren.length) { clearInterval(this.#reloj); this.#reloj = undefined; return; }
    for (const f of this.corren) {
      if (this.#acabo(f.id)) continue; // ya se sabe cómo quedó: solo falta enseñarlo
      const lleva = this.#lleva(f.cosa);
      this.#cambia(f.id, (x) => ({ ...x, lleva }));
      if (lleva > tope(f.cosa)) this.#perdida(f.id);
      else if ((ocupa(f.cosa) || esBloqueo(f.cosa)) && lleva % 4 === 0) this.#pregunta(f); // por si el evento del final se perdió
    }
  }

  #pregunta({ id, cosa }: Fila) {
    const que: Promise<Cosa> = esPlan(cosa) ? pedir(api.GET('/red/planes/{plan}', { params: { path: { plan: id } } })) : esBloqueo(cosa) ? pedir(api.GET('/red/wifi/bloqueos/cambios/{cambio}', { params: { path: { cambio: id } } })) : pedir(api.GET('/acciones/{accion}', { params: { path: { accion: id } } }));
    void que.then((x) => this.llega(x)).catch((f: { estado?: number }) => { if (f.estado === 404) this.#perdida(id); });
  }
}

export const curso = new Curso();
