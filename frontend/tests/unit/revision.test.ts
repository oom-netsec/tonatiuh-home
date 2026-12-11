import { describe, expect, it } from 'vitest';
import { strokes } from '../../src/lib/components/chart';
import { readdirSync, readFileSync } from 'node:fs';
import YAML from 'yaml';
import { create } from '../../simulator/server.mjs';

// What the simulator answers is tied to the contract: otherwise it is tested against itself (audit).
const contract = YAML.parse(readFileSync('../contract/openapi.yaml', 'utf8'));
const declared = Object.keys(contract.paths['/actions'].post.responses);
// …and to the core: every code the simulator returns exists as text in the backend (not invented here).
const goDe = (d: string): string[] => readdirSync(d, { withFileTypes: true }).flatMap((x) => (x.isDirectory() ? goDe(`${d}/${x.name}`) : x.name.endsWith('.go') && !x.name.endsWith('_test.go') ? [readFileSync(`${d}/${x.name}`, 'utf8')] : []));
const core = goDe('../backend/internal').join('\n');

const p = (t: number, v: number | null) => ({ t: new Date(t).toISOString(), v, min: null, max: null });
const H = 36e5;

// 1.21: the core sends the gap (a point without `v`) in the middle and at the end; the chart guesses nothing.
describe('huecos de una serie', () => {
  const segments = (l: ReturnType<typeof p>[]) => (strokes(l, 0, 4 * H, 10).line.match(/M/g) ?? []).length;
  it('un hueco del núcleo entre dos lecturas iguales corta la línea', () => { expect(segments([p(0, 4), p(H, 4), p(2 * H, null), p(3 * H, 4), p(4 * H, 4)])).toBe(2); });
  it('sin hueco, la línea sigue aunque pase mucho entre lecturas', () => { expect(segments([p(0, 4), p(4 * H, 4)])).toBe(1); });
});

describe('el simulador contesta como el ejecutor', () => {
  const asks = (b: object, sim = create() as any) => { try { return sim.handlers.runAction({ b: { value: null, confirmed: false, ...b } }); } catch (f) { expect(declared, 'el contrato declara ese estado').toContain(String((f as { c: number }).c)); expect(core, `el núcleo usa el código «${(f as { code: string }).code}»`).toContain(`"${(f as { code: string }).code}"`); return f as { c: number; code: string }; } };
  it('403 lo que el puerto bloquea, aunque venga confirmado', () => { expect(asks({ action: 'off', port: 'Gi0/2', confirmed: true })).toMatchObject({ c: 403, code: 'protected' }); });
  it('428 en cualquier acción de un puerto con aviso', () => { for (const action of ['description', 'cable_test', 'on']) expect(asks({ action, port: 'Gi0/8', value: 'x' })).toMatchObject({ c: 428 }); });
  it('409 con otra acción en curso', () => { const sim = create() as any; expect(asks({ action: 'save', port: null }, sim)).toMatchObject({ phase: 'in_progress' }); expect(asks({ action: 'save', port: null }, sim)).toMatchObject({ c: 409, code: 'busy' }); });
  it('400 sin puerto, sin PoE o con VLAN que no existe', () => { for (const b of [{ action: 'off', port: null }, { action: 'poe_off', port: 'Gi0/13' }, { action: 'vlan', port: 'Gi0/6', value: '99' }]) expect(asks(b)).toMatchObject({ c: 400 }); });
  it('404 la MAC que nunca se vio; sin puntos la señal de lo que va por cable', () => {
    const { handlers: m } = create() as any, q = new URLSearchParams();
    expect(() => m.macRecord({ p: { mac: '00:00:5e:00:53:fe' }, q })).toThrow('nunca se ha visto');
    expect(m.metric({ p: { key: 'wifi.00:00:5e:00:53:fe.rssi' }, q }).points).toEqual([]);
  });
});
