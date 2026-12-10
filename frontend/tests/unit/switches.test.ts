// Varios switches: nombres de puerto libres y la clave del switch donde hace falta.
import { describe, expect, it } from 'vitest';
import { metric } from '../../src/lib/operations/names';
import { linkOf } from '../../src/lib/network/events';
import { templatePath } from '../../src/lib/network/templates';
import { schedulePath } from '../../src/lib/network/scheduled';
import { withSw, chosen, inPort } from '../../src/lib/network/switches';

const n = (k: string) => metric(k, () => undefined);
const ev = (x: object) => ({ when: '2026-12-01T00:00:00Z', device: null, from: 'up', to: 'down', ...x }) as Parameters<typeof linkOf>[0];

describe('varios switches', () => {
  it('métricas: el principal como antes; los demás, con su clave y cualquier nombre de puerto', () => {
    expect(['sw.Gi0/7.in', 'sw.cpu'].map(n)).toEqual(['Entra por Gi0/7', 'Procesador del switch']);
    expect(['sw-sotano.Te1/1/1.out', 'sw-sotano.Po1.discards', 'sw.eth3.in', 'sw-sotano.cpu', 'sw-sotano.temperature', 'sw-sotano.poe_w'].map(n))
      .toEqual(['Sale por sotano Te1/1/1', 'Descartes por hora de sotano Po1', 'Entra por eth3', 'Procesador de sotano', 'Temperatura de sotano', 'PoE de sotano']);
  });
  it('eventos: un puerto lleva a su switch, se llame como se llame; lo demás, como antes', () => {
    expect(linkOf(ev({ type: 'port', object: 'Gi0/7' }))).toBe('/network/switch?port=Gi0%2F7');
    expect(linkOf(ev({ type: 'speed', object: 'Te1/1/1', switch: 'sotano' }))).toBe('/network/switch?port=Te1%2F1%2F1&switch=sotano');
    expect(linkOf(ev({ type: 'connected', object: '00:00:5e:00:53:01' }))).toBe('/network/record/00:00:5e:00:53:01');
    expect(linkOf(ev({ type: 'roaming', object: 'iPad' }))).toBeNull();
  });
  it('rutas: sin switch elegido, iguales a las de 1.11', () => {
    expect(templatePath('Gi0/9', 'ap')).toBe('/network/switch/template?port=Gi0%2F9&template=ap');
    expect(schedulePath('Gi0/9')).toBe('/network/scheduled-changes?port=Gi0%2F9');
    expect(templatePath('Fa0/2', 'pc', 'sotano')).toBe('/network/switch/template?port=Fa0%2F2&template=pc&switch=sotano');
    expect(schedulePath('Fa0/2', 'sotano')).toBe('/network/scheduled-changes?port=Fa0%2F2&switch=sotano');
    expect(withSw('/network/switch', {}, undefined)).toBe('/network/switch');
  });
  it('la clave elegida: el principal no se escribe', () => {
    expect(chosen(new URL('http://x/network/switch'))).toBeUndefined();
    expect(chosen(new URL('http://x/network/switch?switch=switch'))).toBeUndefined();
    expect(chosen(new URL('http://x/network/switch?switch=sotano'))).toBe('sotano');
    expect(inPort('Gi0/9', undefined)).toBe('Gi0/9');
    expect(inPort('Fa0/1', 'sotano')).toBe('sotano Fa0/1');
  });
});
