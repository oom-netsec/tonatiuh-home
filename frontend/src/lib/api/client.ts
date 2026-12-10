// Cliente tipado: las rutas y los tipos salen de contrato/openapi.yaml; aquí solo se unifican los errores.
import { tr } from '#lib/language/language.svelte';
import createClient from 'openapi-fetch';
import { ready, translate } from '#lib/language/serverTexts';
import type { components, paths } from '#gen/api';
import { OPERATIONS } from '#gen/operations';

export type E = components['schemas'];

export class Failure extends Error {
  constructor(
    public code: string,
    message: string,
    public state: number,
    public detail?: Record<string, unknown>,
    public requestId?: string,
    /** La clave del texto del mensaje (`textos.mensaje`), para reconocer una falla sin depender del código. */
    public key?: string,
  ) {
    super(message);
  }
}

let onLoseSession: () => void = () => {};
export const onSessionLost = (f: () => void) => (onLoseSession = f);

export const api = createClient<paths>({ baseUrl: '/api/v1', credentials: 'same-origin' });

function failure(state: number, body: unknown, path = ''): Failure {
  const c = (body && typeof body === 'object' ? translate(body) : {}) as Partial<E['Error']>;
  // Contrato 1.1: `pin` y `credencial` no tocan la sesión; cualquier otro 401 es que ya no hay.
  // The session check itself answering 401 is not a lost session: whoever asked handles it, and a late one must not undo a login that won the race.
  if (state === 401 && c.code !== 'pin' && c.code !== 'credential' && !path.endsWith('/api/v1/session')) onLoseSession();
  const key = (c as { texts?: { message?: { key?: string } } }).texts?.message?.key;
  return new Failure(c.code ?? `http_${state}`, c.message ?? tr('common.serverReplied', { state }), state, c.detail, c.requestId, key);
}

/** Espera una respuesta del cliente y la convierte en datos o en una `Falla` que se puede leer. */
export async function request<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let r;
  try {
    r = await p;
  } catch {
    throw new Failure('no_network', tr('common.tonatiuhIsntResponding'), 0);
  }
  await ready(!r.response.ok);
  if (!r.response.ok) throw failure(r.response.status, r.error, new URL(r.response.url, 'file:///').pathname /* absolute in the browser; the base only serves node */);
  return translate(r.data as T);
}

/** Archivos (plano, respaldo, bitácora): el cliente tipado no los baja. */
export async function download(path: string, name: string, pin?: string) {
  let r: Response;
  try {
    r = await fetch(`/api/v1${path}`, { credentials: 'same-origin', headers: pin ? { 'X-Pin': pin } : {} });
  } catch {
    throw new Failure('no_network', tr('common.tonatiuhIsntResponding'), 0);
  }
  await ready(!r.ok);
  if (!r.ok) throw failure(r.status, await r.json().catch(() => null));
  const a = document.createElement('a');
  a.href = URL.createObjectURL(await r.blob());
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
}

/** ¿Este rol puede? Sale del contrato (`x-roles`), no de una lista aparte. */
export const roleCan = (role: E['Role'] | undefined, operations: string) => !!role && !!OPERATIONS[operations]?.roles.includes(role);
