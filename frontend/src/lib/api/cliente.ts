// Cliente tipado: las rutas y los tipos salen de contrato/openapi.yaml; aquí solo se unifican los errores.
import { di } from '#lib/idioma/idioma.svelte';
import createClient from 'openapi-fetch';
import { listo, traducir } from '#lib/idioma/servidor';
import type { components, paths } from '#gen/api';
import { OPERACIONES } from '#gen/operaciones';

export type E = components['schemas'];

export class Falla extends Error {
  constructor(
    public codigo: string,
    mensaje: string,
    public estado: number,
    public detalle?: Record<string, unknown>,
    public idPeticion?: string,
    /** La clave del texto del mensaje (`textos.mensaje`), para reconocer una falla sin depender del código. */
    public clave?: string,
  ) {
    super(mensaje);
  }
}

let alPerderSesion: () => void = () => {};
export const cuandoSePierda = (f: () => void) => (alPerderSesion = f);

export const api = createClient<paths>({ baseUrl: '/api/v1', credentials: 'same-origin' });

function falla(estado: number, cuerpo: unknown, ruta = ''): Falla {
  const c = (cuerpo && typeof cuerpo === 'object' ? traducir(cuerpo) : {}) as Partial<E['Error']>;
  // Contrato 1.1: `pin` y `credencial` no tocan la sesión; cualquier otro 401 es que ya no hay.
  // The session check itself answering 401 is not a lost session: whoever asked handles it, and a late one must not undo a login that won the race.
  if (estado === 401 && c.codigo !== 'pin' && c.codigo !== 'credencial' && !ruta.endsWith('/api/v1/sesion')) alPerderSesion();
  const clave = (c as { textos?: { mensaje?: { clave?: string } } }).textos?.mensaje?.clave;
  return new Falla(c.codigo ?? `http_${estado}`, c.mensaje ?? di('comun.servidorContesto', { estado }), estado, c.detalle, c.idPeticion, clave);
}

/** Espera una respuesta del cliente y la convierte en datos o en una `Falla` que se puede leer. */
export async function pedir<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let r;
  try {
    r = await p;
  } catch {
    throw new Falla('sin_red', di('comun.hayRespuestaTonatiuh'), 0);
  }
  await listo(!r.response.ok);
  if (!r.response.ok) throw falla(r.response.status, r.error, new URL(r.response.url, 'file:///').pathname /* absolute in the browser; the base only serves node */);
  return traducir(r.data as T);
}

/** Archivos (plano, respaldo, bitácora): el cliente tipado no los baja. */
export async function bajar(ruta: string, nombre: string, pin?: string) {
  let r: Response;
  try {
    r = await fetch(`/api/v1${ruta}`, { credentials: 'same-origin', headers: pin ? { 'X-Pin': pin } : {} });
  } catch {
    throw new Falla('sin_red', di('comun.hayRespuestaTonatiuh'), 0);
  }
  await listo(!r.ok);
  if (!r.ok) throw falla(r.status, await r.json().catch(() => null));
  const a = document.createElement('a');
  a.href = URL.createObjectURL(await r.blob());
  a.download = nombre;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
}

/** ¿Este rol puede? Sale del contrato (`x-roles`), no de una lista aparte. */
export const puedeRol = (rol: E['Rol'] | undefined, operacion: string) => !!rol && !!OPERACIONES[operacion]?.roles.includes(rol);
