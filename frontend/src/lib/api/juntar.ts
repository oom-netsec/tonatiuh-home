// Every page of a paged list (audit low: lists were cut at 500 without saying so). The cap is for a server that never stops saying «next».
export async function juntarPaginas<T>(pide: (cursor: string | undefined) => Promise<{ datos: T[]; siguiente?: string | null }>, tope = 40): Promise<T[]> {
  const l: T[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < tope; i++) {
    const r = await pide(cursor);
    l.push(...r.datos);
    if (!r.siguiente) break;
    cursor = r.siguiente;
  }
  return l;
}
