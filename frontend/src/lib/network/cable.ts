// La prueba de cable: una línea por par, y si está bien lo dice el estado del contrato, no el texto (en inglés «broken» contiene «ok»).
import { pairText } from '#lib/language/serverTexts';
type Texts = Record<string, { key: string; data?: Record<string, unknown> } | undefined> | undefined;

export function cableLines(text: string, texts: Texts): { text: string; ok: boolean }[] {
  const pairs = texts?.detail?.data?.pairs, parts = text.split(' · ');
  if (!Array.isArray(pairs)) return parts.map((t) => ({ text: t, ok: false }));
  return pairs.map((p: unknown, i) => ({ text: pairText(p) ?? parts[i] ?? '', ok: (p as { state?: unknown } | undefined)?.state === 'ok' }));
}
