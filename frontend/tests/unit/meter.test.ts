import { describe, expect, it } from 'vitest';
import { account, Meter, next } from '../../src/lib/state/meter';

const give = (m: Meter, n: number, ms: number) => { let v = null; for (let i = 0; i < n && !v; i++) v = m.frame(ms); return v; };
describe('subir y bajar de nivel', () => {
  it('20 cuadros lentos seguidos: baja', () => { const m = new Meter(); expect(give(m, 19, 50)).toBe(null); expect(m.frame(50)).toBe('low'); });
  it('un cuadro bueno en medio reinicia la cuenta', () => { const m = new Meter(); give(m, 19, 50); m.frame(16); expect(give(m, 19, 50)).toBe(null); });
  it('fluido: sube; regular: se queda; pobre: baja', () => {
    expect(give(new Meter(), 90, 16.6)).toBe('up');
    expect(give(new Meter(), 90, 21)).toBe(null);
    expect(give(new Meter(), 90, 30)).toBe('low');
  });
  it('tirones aislados impiden subir', () => { const m = new Meter(); let v = null; for (let i = 0; i < 90; i++) v = m.frame(i % 30 ? 16.6 : 33); expect(v).not.toBe('up'); });
  it('una pestaña dormida no cuenta como cuadro lento', () => { const m = new Meter(); for (let i = 0; i < 40; i++) expect(m.frame(5000)).toBe(null); });
  it('un nivel a la vez y sin pasar el techo', () => {
    expect(next('base', 'up', '3d')).toBe('plus');
    expect(next('plus', 'up', 'plus')).toBe('plus');
    expect(next('3d', 'low', '3d')).toBe('plus');
    expect(next('base', 'low', '3d')).toBe('base');
  });
  it('cuenta fps y percentil 1', () => { const c = account([...Array(99).fill(10), 50]); expect(Math.round(c.fps)).toBe(96); expect(c.p1).toBe(100); expect(account(Array.from({ length: 200 }, (_, i) => (i < 3 ? 50 : 10))).p1).toBe(20); });
});
