// Every page of a paged list (audit low: lists were cut at 500 without saying so). The cap is for a server that never stops saying «next».
export async function joinPages<T>(asks: (cursor: string | undefined) => Promise<{ data: T[]; next?: string | null }>, limit = 40): Promise<T[]> {
  const l: T[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < limit; i++) {
    const r = await asks(cursor);
    l.push(...r.data);
    if (!r.next) break;
    cursor = r.next;
  }
  return l;
}
