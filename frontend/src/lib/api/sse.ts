import { listo, traducir } from '#lib/idioma/servidor';
// Lector de SSE sobre fetch: a diferencia de EventSource, deja mandar Last-Event-ID al volver de una pestaña oculta.
export interface Mensaje { id: string | null; evento: string; datos: string }

/** Separa un flujo de texto en mensajes. Guarda lo que llegue a medias. */
export function separador(alMensaje: (m: Mensaje) => void) {
  let resto = '';
  return (trozo: string) => {
    resto = (resto + trozo).replace(/\r\n?/g, '\n');
    if (resto.length > 4e6) throw new Error('SSE sin fin de mensaje'); // una pared de meses no acumula basura
    let i: number;
    while ((i = resto.indexOf('\n\n')) >= 0) {
      const bloque = resto.slice(0, i);
      resto = resto.slice(i + 2);
      const m: Mensaje = { id: null, evento: 'message', datos: '' };
      const datos: string[] = [];
      for (const linea of bloque.split('\n')) {
        if (!linea || linea.startsWith(':')) continue;
        const c = linea.indexOf(':');
        const campo = c < 0 ? linea : linea.slice(0, c);
        const valor = c < 0 ? '' : linea.slice(c + 1).replace(/^ /, '');
        if (campo === 'id') m.id = valor;
        else if (campo === 'event') m.evento = valor;
        else if (campo === 'data') datos.push(valor);
      }
      m.datos = datos.join('\n');
      if (datos.length) alMensaje(m);
    }
  };
}

export async function escuchar(url: string, ultimo: string | null, senal: AbortSignal, alAbrir: () => void, alMensaje: (m: Mensaje) => void) {
  const r = await fetch(url, { credentials: 'same-origin', cache: 'no-store', signal: senal, headers: { accept: 'text/event-stream', ...(ultimo ? { 'Last-Event-ID': ultimo } : {}) } });
  if (!r.ok || !r.body) { await listo(true); const j = traducir((await r.json().catch(() => null)) as { mensaje?: string } | null); throw Object.assign(new Error(j?.mensaje ?? `SSE ${r.status}`), { estado: r.status, mensaje: j?.mensaje ?? null }); }
  alAbrir();
  const come = separador(alMensaje);
  const lector = r.body.pipeThrough(new TextDecoderStream()).getReader();
  for (;;) {
    const { done, value } = await lector.read();
    if (done) return;
    come(value);
  }
}
