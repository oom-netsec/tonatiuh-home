// Catálogo del servidor (contrato 1.5): completo en los dos idiomas, y su intérprete.
import { readFileSync } from 'node:fs';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import YAML from 'yaml';
import errores from '../../src/lib/generado/errores-en';
import en from '../../src/lib/generado/servidor-en';
import enBase from '../../src/lib/idioma/en/base';
import enResto from '../../src/lib/idioma/en/resto';
import esBase from '../../src/lib/idioma/es/base';
import esResto from '../../src/lib/idioma/es/resto';
import { di, idioma } from '../../src/lib/idioma/idioma.svelte';
import { valor } from '../../src/lib/idioma/valores';
import { tipo } from '../../src/lib/formato';
import { asiento, decir, listo, traducir } from '../../src/lib/idioma/servidor';

const lee = (n: string) => YAML.parse(readFileSync(new URL(`../../../contrato/textos/${n}.yaml`, import.meta.url), 'utf8')) as Record<string, any>;
const ES = lee('es'), EN = lee('en'), V = lee('valores');
const TIPOS = ['cadena', 'mac', 'ip', 'puerto', 'entero', 'segundos', 'momento', 'accion', 'campo', 'cadenas', 'puertos', 'pares', 'texto'];
const formas = (m: any): string[] => (typeof m === 'string' ? [m] : [m.one, m.other]);
const huecos = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((x) => x[1]!);

describe('catálogo del servidor', () => {
  it('mismas claves, formas y datos; solo los tipos del contrato', () => {
    expect(Object.keys(EN).sort()).toEqual(Object.keys(ES).sort());
    for (const [k, { datos, texto }] of Object.entries(ES)) {
      for (const t of Object.values(datos)) expect(TIPOS, k).toContain(t);
      expect(typeof EN[k], k).toBe(typeof texto);
      const usados = (m: any) => [...new Set(formas(m).flatMap(huecos))].sort().join();
      for (const h of formas(EN[k]).flatMap(huecos)) expect(Object.keys(datos), k).toContain(h);
      if (typeof texto === 'string') expect(usados(EN[k]), k).toBe(usados(texto));
      for (const s of formas(EN[k])) expect(s.replace(/\{\w+\}/g, ''), k).not.toMatch(/[{}]/);
      if (typeof texto !== 'string') expect(Object.keys(datos), k).toContain('n');
    }
  });
  it('el inglés no deja español: ni acentos (salvo nombres propios) ni la misma frase', () => {
    for (const [k, m] of Object.entries(EN)) for (const s of formas(m)) expect(s.replace('“Preparar”', ''), k).not.toMatch(/[áéíóúñ¿¡«»]|\b(no se|está|puerto|equipo)\b(?!\})/i);
    const IGUALES = ['lugar.switch', 'lugar.switch_descripcion', 'plan.hereda.video', 'respaldo.equipo.otro_switch', 'respaldo.equipo.switch'];
    expect(Object.entries(EN).filter(([k, m]) => !IGUALES.includes(k) && formas(m).join() === formas(ES[k].texto).join() && /[a-z]{4}/.test(formas(m).join().replace(/\{\w+\}/g, ''))).map(([k]) => k)).toEqual([]);
    for (const v of Object.values(V['asiento.que'] as object)) expect(v).not.toMatch(/[áéíóúñ]/);
  });
  it('lo generado es el catálogo entero', () => { expect([...Object.keys(en.textos!), ...Object.keys(errores.textos!)].sort()).toEqual(Object.keys(EN).sort()); });
});

describe('intérprete', () => {
  beforeAll(async () => { idioma.poner('en', { ...enBase, ...enResto }); await listo(true); });
  afterAll(() => { idioma.poner('es', { ...esBase, ...esResto }); });
  const d = (clave: string, datos = {}) => decir({ clave, datos });
  it('datos por tipo', () => {
    expect(d('error.equipo.mac_repetida', { mac: '00:00:5e:00:53:01', de: 'DVR' })).toBe('MAC 00:00:5e:00:53:01 already belongs to “DVR”');
    expect(d('hallazgo.descartes.que', { n: 12345 })).toBe('12,345 output drops in 24 h');
    expect(d('hallazgo.descartes.que', { n: 1 })).toBe('1 output drop in 24 h');
    expect(d('lugar.visto_hace', { hace: 300 })).toBe('seen 5 min ago');
    expect(d('lugar.visto_hace', { hace: 40 })).toBe('seen 40 s ago');
    expect(d('hallazgo.respaldo.fallo_revisar', { espera: 345600 })).toContain('waits 96 h between');
    expect(d('error.accion.vpn', { accion: 'bounce', puerto: 'Gi0/1' })).toContain('“Bounce link” on Gi0/1');
    expect(d('error.equipo.hasta', { campo: 'notas', n: 200 })).toBe('Notes: up to 200 characters');
    expect(d('incidente.ap.titulo', { aps: ['Sala', 'Cuarto'], n: 2 })).toBe('AP Sala and Cuarto went down 2 times');
    expect(d('accion.cambio', { antes: { clave: 'accion.estado.arriba', datos: {} }, despues: { clave: 'accion.estado.sin_enlace', datos: {} } })).toBe('up → on, no link');
    // 1.21: «largo» o «falla a», según `distanciaEs`; sin él, según el estado (bien y sin terminar: largo)
    expect(d('accion.cable', { pares: [{ pines: '1-2', estado: 'bien', distancia: 12, unidad: 'm', distanciaEs: 'largo' }, { pines: '4-5', estado: 'abierto', distancia: null, unidad: null, distanciaEs: null }] })).toBe('pair 1-2 good, length 12 m · pair 4-5 open');
    expect(d('accion.cable', { pares: [{ pines: '3-6', estado: 'abierto', distancia: 4, unidad: 'm', distanciaEs: 'falla' }, { pines: '7-8', estado: 'desconocido', distancia: 9, unidad: 'm', distanciaEs: 'largo' }, { pines: '4-5', estado: 'en corto', distancia: 0, unidad: 'm' }] })).toBe('pair 3-6 open, fault at 4 m · pair 7-8 unknown, length 9 m · pair 4-5 shorted, fault at 0 m');
    expect(d('hallazgo.copias.revisar_cuando', { cuando: '2026-11-28T15:17:00Z' })).toMatch(/Nov 28/);
  });
  it('sin la clave, sin un dato o con otro tipo: nada (queda el español)', () => {
    expect(d('no.existe')).toBeUndefined();
    for (const k of ['constructor', 'toString', '__proto__', 'hasOwnProperty']) {
      expect(d(k), k).toBeUndefined();
      expect(asiento(k), k).toBe(k);
      expect(valor(k), k).toBe(k);
      expect(d('error.accion.vpn', { accion: k, puerto: 'Gi0/1' }), k).toContain(`“${k}”`);
      expect(d('error.equipo.control', { campo: k }), k).toMatch(/^.{4,}: no control/);
      expect(typeof tipo(k), k).toBe('string');
    }
    expect(decir({ clave: 'error.equipo.mac_repetida', datos: Object.create({ mac: 'x', de: 'y' }) })).toBeUndefined(); // heredado no es un dato
    expect(d('error.equipo.mac_repetida', { mac: 'x' })).toBeUndefined();
    expect(d('hallazgo.caidas.que', { n: '3' })).toBeUndefined();
    expect(d('accion.cambio', { antes: { clave: 'no.existe', datos: {} }, despues: { clave: 'accion.estado.arriba', datos: {} } })).toBeUndefined();
    expect(d('incidente.varios.titulo', { puertos: [{ descripcion: 'x' }] })).toBeUndefined();
  });
  it('campos, listas, varios seguidos y anidados; lo demás intacto', () => {
    const x = { a: 1, lista: [{ donde: 'AP Sala', textos: { donde: { clave: 'lugar.ap', datos: { ap: 'Sala' } } } }], hereda: ['nombre', 'raro'], textos: { 'hereda.0': { clave: 'plan.hereda.nombre', datos: {} } }, porque: 'uno. dos.' };
    const y = traducir(x);
    expect(y).toMatchObject({ a: 1, lista: [{ donde: 'AP Sala' }], hereda: ['name', 'raro'], porque: 'uno. dos.' });
    expect(traducir({ porque: 'uno. dos.', textos: { 'porque.0': { clave: 'incidente.internet.porque', datos: {} }, 'porque.1': { clave: 'no.existe', datos: {} } } }).porque).toBe('uno. dos.');
    expect(traducir({ que: 'x', textos: { otro: { clave: 'lugar.fuera', datos: {} } } })).toEqual({ que: 'x', textos: { otro: { clave: 'lugar.fuera', datos: {} } } });
    expect(traducir(null)).toBe(null);
    expect(traducir('hola')).toBe('hola');
    expect(asiento('entrar')).toBe('sign in');
    expect(asiento('nuevo')).toBe('nuevo');
  });
  it('lo que escribió alguien de derecha a izquierda, o con marcas de dirección, no voltea la frase', () => {
    expect(d('lugar.ap', { ap: 'Sala' })).toBe('AP Sala'); // lo normal, sin marcas invisibles
    expect(d('error.equipo.mac_repetida', { mac: 'm', de: 'שלום' })).toBe('MAC m already belongs to “\u2068שלום\u2069”');
    expect(d('lugar.ap', { ap: 'a\u202eb' })).toBe('AP \u2068ab\u2069');
    expect(di('casa.escalera', { nombre: 'سلم' })).toBe('Escalera \u2068سلم\u2069');
  });
  it('en español no cambia nada', () => {
    idioma.poner('es', { ...esBase, ...esResto });
    const x = { mensaje: 'Hola', textos: { mensaje: { clave: 'error.pin.falta', datos: {} } } };
    expect(traducir(x)).toBe(x);
    expect(asiento('entrar')).toBe('entrar');
    idioma.poner('en', { ...enBase, ...enResto });
  });
});
