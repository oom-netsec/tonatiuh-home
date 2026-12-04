import { describe, expect, it } from 'vitest';
import { cuenta, Medidor, siguiente } from '../../src/lib/estado/medidor';

const dar = (m: Medidor, n: number, ms: number) => { let v = null; for (let i = 0; i < n && !v; i++) v = m.cuadro(ms); return v; };
describe('subir y bajar de nivel', () => {
  it('20 cuadros lentos seguidos: baja', () => { const m = new Medidor(); expect(dar(m, 19, 50)).toBe(null); expect(m.cuadro(50)).toBe('baja'); });
  it('un cuadro bueno en medio reinicia la cuenta', () => { const m = new Medidor(); dar(m, 19, 50); m.cuadro(16); expect(dar(m, 19, 50)).toBe(null); });
  it('fluido: sube; regular: se queda; pobre: baja', () => {
    expect(dar(new Medidor(), 90, 16.6)).toBe('sube');
    expect(dar(new Medidor(), 90, 21)).toBe(null);
    expect(dar(new Medidor(), 90, 30)).toBe('baja');
  });
  it('tirones aislados impiden subir', () => { const m = new Medidor(); let v = null; for (let i = 0; i < 90; i++) v = m.cuadro(i % 30 ? 16.6 : 33); expect(v).not.toBe('sube'); });
  it('una pestaña dormida no cuenta como cuadro lento', () => { const m = new Medidor(); for (let i = 0; i < 40; i++) expect(m.cuadro(5000)).toBe(null); });
  it('un nivel a la vez y sin pasar el techo', () => {
    expect(siguiente('base', 'sube', 'tresd')).toBe('plus');
    expect(siguiente('plus', 'sube', 'plus')).toBe('plus');
    expect(siguiente('tresd', 'baja', 'tresd')).toBe('plus');
    expect(siguiente('base', 'baja', 'tresd')).toBe('base');
  });
  it('cuenta fps y percentil 1', () => { const c = cuenta([...Array(99).fill(10), 50]); expect(Math.round(c.fps)).toBe(96); expect(c.p1).toBe(100); expect(cuenta(Array.from({ length: 200 }, (_, i) => (i < 3 ? 50 : 10))).p1).toBe(20); });
});
