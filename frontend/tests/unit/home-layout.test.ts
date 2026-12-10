// The house request is shared: two entries at once (the first session check and a wall key) ask once and keep it (found while taking the launch screenshots; audit 0.3.1 F3, F4).
import { beforeEach, describe, expect, it, vi } from 'vitest';

type Open = { ok: (m: unknown) => void; not: (f: unknown) => void };
const network = vi.hoisted(() => ({ open: [] as Open[] }));
vi.mock('#lib/api/client', () => ({ api: { GET: () => null }, request: () => new Promise((ok, not) => network.open.push({ ok, not })) }));
const { homeLayout } = await import('../../src/lib/home/layout.svelte');
const iso = await import('../../src/lib/home/iso');
const layout = (id: string) => ({ lot: [800, 1000], floors: [{ id, title: id, rooms: [], stairs: null, entrance: null }] });
const floors = () => iso.home.floors.map((p) => p.id);
const logout = () => new Promise((ok) => setTimeout(ok, 0));

beforeEach(() => { homeLayout.forget(); network.open.length = 0; });

describe('the house request', () => {
  it('two callers at once: one request, and both end with the house', async () => {
    const a = homeLayout.fetch(), b = homeLayout.fetch();
    expect(network.open).toHaveLength(1);
    network.open[0]!.ok(layout('pb'));
    await Promise.all([a, b]);
    expect(floors()).toEqual(['pb']);
  });

  it('a failed request frees the slot for the next caller', async () => {
    const a = homeLayout.fetch();
    network.open[0]!.not({ state: 401 }); // a 401 sets no retry timer
    await a;
    void homeLayout.fetch();
    expect(network.open).toHaveLength(2);
  });

  it('olvidar() during a request: the old answer is dropped and its end does not free the newer slot', async () => {
    const a = homeLayout.fetch();
    homeLayout.forget();
    const b = homeLayout.fetch();
    expect(network.open).toHaveLength(2);
    network.open[0]!.ok(layout('other-account'));
    await a;
    await logout();
    expect(floors()).toEqual([]);
    const c = homeLayout.fetch(); // still shares the newer request
    expect(network.open).toHaveLength(2);
    network.open[1]!.ok(layout('pb'));
    await Promise.all([b, c]);
    expect(floors()).toEqual(['pb']);
  });

  it('renovar() alongside traer(): the newer answer wins, whichever arrives first', async () => {
    const a = homeLayout.fetch(), r = homeLayout.renew();
    expect(network.open).toHaveLength(2);
    network.open[1]!.ok(layout('new'));
    await r;
    network.open[0]!.ok(layout('old'));
    await a;
    expect(floors()).toEqual(['new']);
  });
});
