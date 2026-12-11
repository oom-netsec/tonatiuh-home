// Server catalog: complete in both languages, and its interpreter.
import { readFileSync } from 'node:fs';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import YAML from 'yaml';
import errors from '../../src/lib/generated/errors-en';
import en from '../../src/lib/generated/server-en';
import inBase from '../../src/lib/language/en/base';
import inRest from '../../src/lib/language/en/rest';
import isBase from '../../src/lib/language/es/base';
import isRest from '../../src/lib/language/es/rest';
import { tr, language } from '../../src/lib/language/language.svelte';
import { value } from '../../src/lib/language/values';
import { type } from '../../src/lib/format';
import { auditEntry, say, ready, translate } from '../../src/lib/language/serverTexts';

const reads = (n: string) => YAML.parse(readFileSync(new URL(`../../../contract/texts/${n}.yaml`, import.meta.url), 'utf8')) as Record<string, any>;
const IS = reads('es'), IN = reads('en'), V = reads('values');
const TYPES = ['string', 'mac', 'ip', 'port', 'integer', 'seconds', 'moment', 'action', 'field', 'strings', 'ports', 'pairs', 'text'];
const shapes = (m: any): string[] => (typeof m === 'string' ? [m] : [m.one, m.other]);
const gaps = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((x) => x[1]!);

describe('catálogo del servidor', () => {
  it('mismas claves, formas y datos; solo los tipos del contrato', () => {
    expect(Object.keys(IN).sort()).toEqual(Object.keys(IS).sort());
    for (const [k, { data, text }] of Object.entries(IS)) {
      for (const t of Object.values(data)) expect(TYPES, k).toContain(t);
      expect(typeof IN[k], k).toBe(typeof text);
      const used = (m: any) => [...new Set(shapes(m).flatMap(gaps))].sort().join();
      for (const h of shapes(IN[k]).flatMap(gaps)) expect(Object.keys(data), k).toContain(h);
      if (typeof text === 'string') expect(used(IN[k]), k).toBe(used(text));
      for (const s of shapes(IN[k])) expect(s.replace(/\{\w+\}/g, ''), k).not.toMatch(/[{}]/);
      if (typeof text !== 'string') expect(Object.keys(data), k).toContain('n');
    }
  });
  it('el inglés no deja español: ni acentos (salvo nombres propios) ni la misma frase', () => {
    for (const [k, m] of Object.entries(IN)) for (const s of shapes(m)) expect(s.replace('“Preparar”', ''), k).not.toMatch(/[áéíóúñ¿¡«»]|\b(no se|está|puerto|equipo)\b(?!\})/i);
    const EQUAL = ['bambu.error', 'location.switch', 'location.switch_description', 'plan.inherits.video', 'backup.device.other_switch', 'backup.device.switch'];
    expect(Object.entries(IN).filter(([k, m]) => !EQUAL.includes(k) && shapes(m).join() === shapes(IS[k].text).join() && /[a-z]{4}/.test(shapes(m).join().replace(/\{\w+\}/g, ''))).map(([k]) => k)).toEqual([]);
    for (const v of Object.values(V['auditEntry.what'] as object)) expect(v).not.toMatch(/[áéíóúñ]/);
  });
  it('lo generado es el catálogo entero', () => { expect([...Object.keys(en.texts!), ...Object.keys(errors.texts!)].sort()).toEqual(Object.keys(IN).sort()); });
});

describe('intérprete', () => {
  beforeAll(async () => { language.set('en', { ...inBase, ...inRest }); await ready(true); });
  afterAll(() => { language.set('es', { ...isBase, ...isRest }); });
  const d = (key: string, data = {}) => say({ key, data });
  it('datos por tipo', () => {
    expect(d('error.device.duplicate_mac', { mac: '00:00:5e:00:53:01', from: 'DVR' })).toBe('MAC 00:00:5e:00:53:01 already belongs to “DVR”');
    expect(d('finding.discards.what', { n: 12345 })).toBe('12,345 output drops in 24 h');
    expect(d('finding.discards.what', { n: 1 })).toBe('1 output drop in 24 h');
    expect(d('location.seen_ago', { ago: 300 })).toBe('seen 5 min ago');
    expect(d('location.seen_ago', { ago: 40 })).toBe('seen 40 s ago');
    expect(d('finding.backup.failed_review', { wait: 345600 })).toContain('waits 96 h between');
    expect(d('error.action.vpn', { action: 'bounce', port: 'Gi0/1' })).toContain('“Bounce link” on Gi0/1');
    expect(d('error.device.until', { field: 'notes', n: 200 })).toBe('Notes: up to 200 characters');
    expect(d('incident.ap.title', { aps: ['Sala', 'Cuarto'], n: 2 })).toBe('AP Sala and Cuarto went down 2 times');
    expect(d('action.change', { before: { key: 'action.state.up', data: {} }, after: { key: 'action.state.no_link', data: {} } })).toBe('up → on, no link');
    // 1.21: «largo» or «falla a», per `isDistance`; without it, per the state (good and unfinished: largo)
    expect(d('action.cable', { pairs: [{ pins: '1-2', state: 'ok', distance: 12, unit: 'm', isDistance: 'length' }, { pins: '4-5', state: 'open', distance: null, unit: null, isDistance: null }] })).toBe('pair 1-2 good, length 12 m · pair 4-5 open');
    expect(d('action.cable', { pairs: [{ pins: '3-6', state: 'open', distance: 4, unit: 'm', isDistance: 'failure' }, { pins: '7-8', state: 'unknown', distance: 9, unit: 'm', isDistance: 'length' }, { pins: '4-5', state: 'shorted', distance: 0, unit: 'm' }] })).toBe('pair 3-6 open, fault at 4 m · pair 7-8 unknown, length 9 m · pair 4-5 shorted, fault at 0 m');
    expect(d('finding.archives.review_when', { when: '2026-11-28T15:17:00Z' })).toMatch(/Nov 28/);
  });
  it('sin la clave, sin un dato o con otro tipo: nada (queda el español)', () => {
    expect(d('not.exists')).toBeUndefined();
    for (const k of ['constructor', 'toString', '__proto__', 'hasOwnProperty']) {
      expect(d(k), k).toBeUndefined();
      expect(auditEntry(k), k).toBe(k);
      expect(value(k), k).toBe(k);
      expect(d('error.action.vpn', { action: k, port: 'Gi0/1' }), k).toContain(`“${k}”`);
      expect(d('error.device.control', { field: k }), k).toMatch(/^.{4,}: no control/);
      expect(typeof type(k), k).toBe('string');
    }
    expect(say({ key: 'error.device.duplicate_mac', data: Object.create({ mac: 'x', from: 'y' }) })).toBeUndefined(); // inherited is not data
    expect(d('error.device.duplicate_mac', { mac: 'x' })).toBeUndefined();
    expect(d('finding.outages.what', { n: '3' })).toBeUndefined();
    expect(d('action.change', { before: { key: 'not.exists', data: {} }, after: { key: 'action.state.up', data: {} } })).toBeUndefined();
    expect(d('incident.several.title', { ports: [{ description: 'x' }] })).toBeUndefined();
  });
  it('campos, listas, varios seguidos y anidados; lo demás intacto', () => {
    const x = { a: 1, list: [{ where: 'AP Sala', texts: { where: { key: 'location.ap', data: { ap: 'Sala' } } } }], inherits: ['name', 'odd'], texts: { 'inherits.0': { key: 'plan.inherits.name', data: {} } }, why: 'uno. dos.' };
    const y = translate(x);
    expect(y).toMatchObject({ a: 1, list: [{ where: 'AP Sala' }], inherits: ['name', 'odd'], why: 'uno. dos.' });
    expect(translate({ why: 'uno. dos.', texts: { 'why.0': { key: 'incident.internet.why', data: {} }, 'why.1': { key: 'not.exists', data: {} } } }).why).toBe('uno. dos.');
    expect(translate({ what: 'x', texts: { other: { key: 'location.outside', data: {} } } })).toEqual({ what: 'x', texts: { other: { key: 'location.outside', data: {} } } });
    expect(translate(null)).toBe(null);
    expect(translate('hello')).toBe('hello');
    expect(auditEntry('login')).toBe('sign in');
    expect(auditEntry('new')).toBe('new');
  });
  it('lo que escribió alguien de derecha a izquierda, o con marcas de dirección, no voltea la frase', () => {
    expect(d('location.ap', { ap: 'Sala' })).toBe('AP Sala'); // the normal case, without invisible marks
    expect(d('error.device.duplicate_mac', { mac: 'm', from: 'שלום' })).toBe('MAC m already belongs to “\u2068שלום\u2069”');
    expect(d('location.ap', { ap: 'a\u202eb' })).toBe('AP \u2068ab\u2069');
    expect(tr('home.stairs', { name: 'سلم' })).toBe('Stairs \u2068سلم\u2069');
  });
  it('en español se dice desde el catálogo en español', async () => {
    language.set('es', { ...isBase, ...isRest }); await ready(true);
    const x = { message: 'Hola', texts: { message: { key: 'error.pin.missing', data: {} } } };
    expect(translate(x).message).not.toBe('Hola');
    expect(auditEntry('login')).toBe('login');
    language.set('en', { ...inBase, ...inRest });
  });
});
