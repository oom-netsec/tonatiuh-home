// Audit 0.4: what the mechanical rename did not reach (N1, N3, N6, N7).
import { describe, expect, it } from 'vitest';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { withoutRevision } from '../../src/lib/format';
import { waitsForErrors } from '../../src/lib/state/live.svelte';

const files = (d: string): string[] => readdirSync(d, { withFileTypes: true }).flatMap((f) => (f.isDirectory() ? files(join(d, f.name)) : [join(d, f.name)]));

describe('renames 0.4', () => {
  it('N1: every /marca/ image the app names is one the generator writes', () => {
    const named = new Set(files('src').flatMap((f) => readFileSync(f, 'utf8').match(/\/marca\/[a-z0-9-]+\.svg/g) ?? []));
    expect(named.size).toBeGreaterThan(0);
    for (const n of named) expect(existsSync(`static${n}`), n).toBe(true);
  });
  it('N3: the executor texts travel in the base catalogs, not only in the error ones', () => {
    for (const l of ['en', 'es']) expect(readFileSync(`src/lib/generated/server-${l}.ts`, 'utf8')).toContain('"error.executor.not_answering"');
  });
  it('N6: a failed action, task, plan or Wi-Fi block waits for the error catalog', () => {
    expect(waitsForErrors('action', '{"phase":"failed"}')).toBe(true);
    expect(waitsForErrors('wifiBlock', '{"phase":"failed"}')).toBe(true);
    expect(waitsForErrors('action', '{"phase":"done"}')).toBe(false);
    expect(waitsForErrors('summary', '{"phase":"failed"}')).toBe(false);
  });
  it('N7: the revision suffix goes, in both spellings (old rows are never rewritten)', () => {
    const id = '0f8fad5b-d9cb-469f-a165-70867728950e';
    expect(withoutRevision(`Changed the name (revision ${id})`)).toBe('Changed the name');
    expect(withoutRevision(`Cambió el nombre (revisión ${id})`)).toBe('Cambió el nombre');
    expect(withoutRevision('Nothing to strip')).toBe('Nothing to strip');
  });
});

describe('N11', () => {
  it('every event the simulator writes by name is one of the contract', async () => {
    const { EVENTS } = await import('../../src/lib/generated/events');
    const named = [...readFileSync('simulator/server.mjs', 'utf8').matchAll(/event: ([a-zA-Z]+)\\n/g)].map((m) => m[1]);
    expect(named.length).toBeGreaterThan(0);
    for (const n of named) expect(EVENTS as readonly string[], n).toContain(n);
  });
});
