// Audit low: lists were cut at 500 (and 200) without saying so. Now every page is followed.
import { describe, expect, it } from 'vitest';
import { juntarPaginas } from '../../src/lib/api/juntar';

describe('all pages', () => {
  it('follows «siguiente» until there is none', async () => {
    const pedidas: (string | undefined)[] = [];
    const l = await juntarPaginas(async (cursor) => { pedidas.push(cursor); return cursor === undefined ? { datos: [1, 2], siguiente: 'a' } : cursor === 'a' ? { datos: [3], siguiente: 'b' } : { datos: [4], siguiente: null }; });
    expect(l).toEqual([1, 2, 3, 4]);
    expect(pedidas).toEqual([undefined, 'a', 'b']);
  });
  it('a server that keeps saying «next» does not hang it: it stops at a cap', async () => {
    let n = 0;
    const l = await juntarPaginas(async () => ({ datos: [n++], siguiente: 'otra' }), 5);
    expect(l).toHaveLength(5);
  });
});
