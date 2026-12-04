import { describe, expect, it } from 'vitest';
import { trazos } from '../../src/lib/componentes/grafica';
import { readdirSync, readFileSync } from 'node:fs';
import YAML from 'yaml';
import { crear } from '../../simulador/servidor.mjs';

// Lo que el simulador contesta se ata al contrato: si no, se prueba contra sí mismo (auditoría).
const contrato = YAML.parse(readFileSync('../contrato/openapi.yaml', 'utf8'));
const declarados = Object.keys(contrato.paths['/acciones'].post.responses);
// …y al núcleo: cada código que devuelve el simulador existe como texto en el backend (no inventado aquí).
const goDe = (d: string): string[] => readdirSync(d, { withFileTypes: true }).flatMap((x) => (x.isDirectory() ? goDe(`${d}/${x.name}`) : x.name.endsWith('.go') && !x.name.endsWith('_test.go') ? [readFileSync(`${d}/${x.name}`, 'utf8')] : []));
const nucleo = goDe('../backend/internal').join('\n');

const p = (t: number, v: number | null) => ({ t: new Date(t).toISOString(), v, min: null, max: null });
const H = 36e5;

// 1.21: el núcleo manda el hueco (un punto sin `v`) en medio y al final; la gráfica no adivina nada.
describe('huecos de una serie', () => {
  const tramos = (l: ReturnType<typeof p>[]) => (trazos(l, 0, 4 * H, 10).linea.match(/M/g) ?? []).length;
  it('un hueco del núcleo entre dos lecturas iguales corta la línea', () => { expect(tramos([p(0, 4), p(H, 4), p(2 * H, null), p(3 * H, 4), p(4 * H, 4)])).toBe(2); });
  it('sin hueco, la línea sigue aunque pase mucho entre lecturas', () => { expect(tramos([p(0, 4), p(4 * H, 4)])).toBe(1); });
});

describe('el simulador contesta como el ejecutor', () => {
  const pide = (b: object, sim = crear() as any) => { try { return sim.manejadores.ejecutarAccion({ b: { valor: null, confirmado: false, ...b } }); } catch (f) { expect(declarados, 'el contrato declara ese estado').toContain(String((f as { c: number }).c)); expect(nucleo, `el núcleo usa el código «${(f as { codigo: string }).codigo}»`).toContain(`"${(f as { codigo: string }).codigo}"`); return f as { c: number; codigo: string }; } };
  it('403 lo que el puerto bloquea, aunque venga confirmado', () => { expect(pide({ accion: 'apagar', puerto: 'Gi0/3', confirmado: true })).toMatchObject({ c: 403, codigo: 'protegido' }); });
  it('428 en cualquier acción de un puerto con aviso', () => { for (const accion of ['descripcion', 'probar_cable', 'prender']) expect(pide({ accion, puerto: 'Gi0/1', valor: 'x' })).toMatchObject({ c: 428 }); });
  it('409 con otra acción en curso', () => { const sim = crear() as any; expect(pide({ accion: 'guardar', puerto: null }, sim)).toMatchObject({ fase: 'en_curso' }); expect(pide({ accion: 'guardar', puerto: null }, sim)).toMatchObject({ c: 409, codigo: 'ocupado' }); });
  it('400 sin puerto, sin PoE o con VLAN que no existe', () => { for (const b of [{ accion: 'apagar', puerto: null }, { accion: 'poe_apagar', puerto: 'Gi0/13' }, { accion: 'vlan', puerto: 'Gi0/6', valor: '99' }]) expect(pide(b)).toMatchObject({ c: 400 }); });
  it('404 la MAC que nunca se vio; sin puntos la señal de lo que va por cable', () => {
    const { manejadores: m } = crear() as any, q = new URLSearchParams();
    expect(() => m.expedienteMac({ p: { mac: '00:00:5e:00:53:fe' }, q })).toThrow('nunca se ha visto');
    expect(m.metrica({ p: { clave: 'wifi.02:00:5e:00:00:fe.rssi' }, q }).puntos).toEqual([]);
  });
});
