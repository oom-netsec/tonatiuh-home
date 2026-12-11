// Typed client: paths and types come from contract/openapi.yaml; here the errors are only unified.
import { tr } from '#lib/language/language.svelte';
import createClient from 'openapi-fetch';
import { carriesErrorText, ready, translate } from '#lib/language/serverTexts';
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
    /** The key of the message text (`texts.message`), to recognise a failure without relying on the code. */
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
  // Contract 1.1: `pin` and `credential` leave the session alone; any other 401 means there is none any more.
  // The session check itself answering 401 is not a lost session: whoever asked handles it, and a late one must not undo a login that won the race.
  if (state === 401 && c.code !== 'pin' && c.code !== 'credential' && !path.endsWith('/api/v1/session')) onLoseSession();
  const key = (c as { texts?: { message?: { key?: string } } }).texts?.message?.key;
  return new Failure(c.code ?? `http_${state}`, c.message ?? tr('common.serverReplied', { state }), state, c.detail, c.requestId, key);
}

/** Awaits a client response and turns it into data or into a readable `Failure`. */
export async function request<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let r;
  try {
    r = await p;
  } catch {
    throw new Failure('no_network', tr('common.tonatiuhIsntResponding'), 0);
  }
  await ready(!r.response.ok || carriesErrorText(r.data));
  if (!r.response.ok) throw failure(r.response.status, r.error, new URL(r.response.url, 'file:///').pathname /* absolute in the browser; the base only serves node */);
  return translate(r.data as T);
}

/** Files (floor plan, backup, audit log): the typed client does not download them. */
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

/** Can this role do it? Comes from the contract (`x-roles`), not from a separate list. */
export const roleCan = (role: E['Role'] | undefined, operations: string) => !!role && !!OPERATIONS[operations]?.roles.includes(role);
