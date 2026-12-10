// Audit low: lists were cut at 500 (and 200) without saying so. Now every page is followed.
import { describe, expect, it } from 'vitest';
import { joinPages } from '../../src/lib/api/join';

describe('all pages', () => {
  it('follows «siguiente» until there is none', async () => {
    const requested: (string | undefined)[] = [];
    const l = await joinPages(async (cursor) => { requested.push(cursor); return cursor === undefined ? { data: [1, 2], next: 'a' } : cursor === 'a' ? { data: [3], next: 'b' } : { data: [4], next: null }; });
    expect(l).toEqual([1, 2, 3, 4]);
    expect(requested).toEqual([undefined, 'a', 'b']);
  });
  it('a server that keeps saying «next» does not hang it: it stops at a cap', async () => {
    let n = 0;
    const l = await joinPages(async () => ({ data: [n++], next: 'otra' }), 5);
    expect(l).toHaveLength(5);
  });
});
