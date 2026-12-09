import { laCasa } from '#lib/casa/maqueta.svelte';
import { olvidarCasa } from './lecturas';
import { api, cuandoSePierda, Falla, pedir, puedeRol, type E } from '#lib/api/cliente';

type Estado = 'mirando' | 'fuera' | 'dentro' | 'sin_red';

class Sesion {
  estado = $state<Estado>('mirando');
  datos = $state.raw<E['Sesion'] | null>(null);
  /** Por qué no se pudo saber si hay sesión (503, sin red) */
  motivo = $state('');
  rol = $derived(this.datos?.rol);
  esAdmin = $derived(this.rol === 'admin');

  puede = (operacion: string) => puedeRol(this.rol, operacion);

  async #entra(s: E['Sesion']) {
    await laCasa.traer();
    this.datos = s;
    this.estado = 'dentro';
  }

  async mirar() {
    try {
      await this.#entra(await pedir(api.GET('/sesion')));
    } catch (f) {
      // A key or a password got in, or is getting in (waiting for the house), while this check was on its way: its answer is older.
      if (this.estado === 'dentro' || this.#entrando) return;
      this.#sin(f);
    }
  }

  #sin(f: unknown) {
    this.datos = null;
    this.estado = f instanceof Falla && f.estado === 401 ? 'fuera' : 'sin_red';
    this.motivo = f instanceof Falla && f.estado ? f.message : '';
  }

  #entrando = 0;
  async #con(p: Parameters<typeof pedir<E['Sesion']>>[0]) {
    this.#entrando++;
    try {
      await this.#entra(await pedir(p));
    } catch (f) {
      if (this.estado === 'mirando') this.#sin(f); // a session check it silenced still leaves an answer on screen
      throw f;
    } finally {
      this.#entrando--;
    }
  }

  entrar(usuario: string, contrasena: string) { return this.#con(api.POST('/sesion', { body: { usuario, contrasena } })); }

  entrarPared(llave: string) { return this.#con(api.POST('/sesion/pared', { body: { llave } })); }

  async salir() {
    try {
      await pedir(api.DELETE('/sesion'));
    } finally {
      this.perder();
    }
  }

  perder() {
    laCasa.olvidar();
    olvidarCasa();
    this.datos = null;
    this.estado = 'fuera';
  }

  async preferir(cambio: Partial<E['Preferencias']>) {
    if (!this.datos) return;
    const antes = this.datos;
    this.datos = { ...antes, preferencias: { ...antes.preferencias, ...cambio } }; // se ve al instante
    try {
      await pedir(api.PUT('/sesion/preferencias', { body: this.datos.preferencias }));
    } catch (f) {
      this.datos = antes;
      throw f;
    }
  }
}

export const sesion = new Sesion();
cuandoSePierda(() => sesion.perder());
