import { ready, translate } from '#lib/language/serverTexts';
// Lector de SSE sobre fetch: a diferencia de EventSource, deja mandar Last-Event-ID al volver de una pestaña oculta.
export interface Message { id: string | null; event: string; data: string }

/** Separa un flujo de texto en mensajes. Guarda lo que llegue a medias. */
export function separator(onMessage: (m: Message) => void) {
  let rest = '';
  return (chunk: string) => {
    rest = (rest + chunk).replace(/\r\n?/g, '\n');
    if (rest.length > 4e6) throw new Error('SSE sin fin de mensaje'); // una pared de meses no acumula basura
    let i: number;
    while ((i = rest.indexOf('\n\n')) >= 0) {
      const block = rest.slice(0, i);
      rest = rest.slice(i + 2);
      const m: Message = { id: null, event: 'message', data: '' };
      const data: string[] = [];
      for (const line of block.split('\n')) {
        if (!line || line.startsWith(':')) continue;
        const c = line.indexOf(':');
        const field = c < 0 ? line : line.slice(0, c);
        const value = c < 0 ? '' : line.slice(c + 1).replace(/^ /, '');
        if (field === 'id') m.id = value;
        else if (field === 'event') m.event = value;
        else if (field === 'data') data.push(value);
      }
      m.data = data.join('\n');
      if (data.length) onMessage(m);
    }
  };
}

export async function listen(url: string, last: string | null, signal: AbortSignal, onOpen: () => void, onMessage: (m: Message) => void) {
  const r = await fetch(url, { credentials: 'same-origin', cache: 'no-store', signal: signal, headers: { accept: 'text/event-stream', ...(last ? { 'Last-Event-ID': last } : {}) } });
  if (!r.ok || !r.body) { await ready(true); const j = translate((await r.json().catch(() => null)) as { message?: string } | null); throw Object.assign(new Error(j?.message ?? `SSE ${r.status}`), { state: r.status, message: j?.message ?? null }); }
  onOpen();
  const come = separator(onMessage);
  const viewer = r.body.pipeThrough(new TextDecoderStream()).getReader();
  for (;;) {
    const { done, value } = await viewer.read();
    if (done) return;
    come(value);
  }
}
