// La prueba de cable: una línea por par, y si está bien lo dice el estado del contrato, no el texto (en inglés «broken» contiene «ok»).
import { textoPar } from '#lib/idioma/servidor';
type Textos = Record<string, { clave: string; datos?: Record<string, unknown> } | undefined> | undefined;

export function lineasCable(texto: string, textos: Textos): { texto: string; ok: boolean }[] {
  const pares = textos?.detalle?.datos?.pares, partes = texto.split(' · ');
  if (!Array.isArray(pares)) return partes.map((t) => ({ texto: t, ok: false }));
  return pares.map((p: unknown, i) => ({ texto: textoPar(p) ?? partes[i] ?? '', ok: (p as { estado?: unknown } | undefined)?.estado === 'bien' }));
}
