// Add device: the brand and model finder over the supported-device catalog (contract/devices.yaml).
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import YAML from 'yaml';
import { find, glob, guideUrl, webUrl, words, type Entry } from '../../src/lib/devices/catalog';

const entry = (id: string, brand: string, family: string, models: string[], connector = 'snmp'): Entry => ({ id, brand, family, models, connector, available: true, guide: `docs/devices/${id}.md#x`, sees: [], misses: [], steps: [], texts: {} });
const ALL = [entry('tl_omada', 'TP-Link', 'Omada', ['OC200', 'OC3*']), entry('cisco_sb', 'Cisco', 'Small Business switches', ['SG*', 'CBS*']), entry('ng_plus', 'Netgear', 'Plus switches', ['GS30?E', 'GS308E'], 'discovery'), entry('tl_jet', 'TP-Link', 'JetStream', ['TL-SG2008']), entry('else', 'any', 'Anything else', ['*'], 'discovery')];
const ids = (l: Entry[]) => l.map((e) => e.id);

describe('find', () => {
  it('with nothing typed, everything, in the catalog order', () => {
    expect(ids(find(ALL, ''))).toEqual(['tl_omada', 'cisco_sb', 'ng_plus', 'tl_jet', 'else']);
    expect(ids(find(ALL, '   '))).toHaveLength(5);
  });
  it('matches brand, family or model, ignoring case, accents and dashes', () => {
    expect(ids(find(ALL, 'omada'))).toEqual(['tl_omada']);
    expect(ids(find(ALL, 'tplink'))).toEqual(['tl_omada', 'tl_jet']);
    expect(ids(find(ALL, 'gs308e'))).toEqual(['ng_plus']);
    expect(ids(find(ALL, 'OMÁDA'))).toEqual(['tl_omada']);
    expect(ids(find(ALL, 'switches'))).toEqual(['cisco_sb', 'ng_plus']);
  });
  it('a full model matches its glob, case-insensitive; «*» alone matches no typed model', () => {
    expect(ids(find(ALL, 'cbs350-8t-e-2g'))).toEqual(['cisco_sb']);
    expect(ids(find(ALL, 'gs305e'))).toEqual(['ng_plus']);
    expect(ids(find(ALL, 'oc300'))).toEqual(['tl_omada']);
    expect(ids(find(ALL, 'xyz-1'))).toEqual([]);
  });
  it('every word has to match somewhere; «any» is not searched as a brand', () => {
    expect(ids(find(ALL, 'tp-link oc200'))).toEqual(['tl_omada']);
    expect(ids(find(ALL, 'netgear oc200'))).toEqual([]);
    expect(ids(find(ALL, 'anything'))).toEqual(['else']);
    // Translated, «any» arrives in the language's words and keeps its text key: still not a brand.
    expect(ids(find([{ ...ALL[4]!, brand: 'Cualquier marca', texts: { brand: { key: 'device.brand.any', data: {} } } }], 'marca'))).toEqual([]);
  });
});

describe('find, natural searches (audit 0.4 K6)', () => {
  const MORE = [entry('tapo', 'TP-Link', 'Tapo cameras', ['Tapo C*', 'C1*', 'C2*']), entry('mikrotik', 'MikroTik', 'RouterOS', ['*']), entry('fritz', 'AVM', 'FRITZ!Box', ['FRITZ!Box *']), entry('ng_plus', 'Netgear', 'Plus switches', ['GS3*E']), entry('deco', 'TP-Link', 'Deco mesh', ['Deco*']), entry('else', 'any', 'Anything else', ['*'], 'discovery')];
  it('brand plus model: the brand words match the brand, the rest has to be a model', () => {
    expect(ids(find(MORE, 'netgear GS308E'))).toEqual(['ng_plus']);
    expect(ids(find(MORE, 'FRITZ!Box 7590'))).toEqual(['fritz']); // as the device names itself: punctuation is part of a model
    expect(ids(find(MORE, 'tp-link tapo c200'))).toEqual(['tapo']);
    expect(ids(find(MORE, 'tp-link deco m5'))).toEqual(['deco']);
    expect(ids(find(MORE, 'netgear C200'))).toEqual([]);
  });
  it('a «*» brand is found by its brand with any model, never by a model alone', () => {
    expect(ids(find(MORE, 'mikrotik RB5009'))).toEqual(['mikrotik']);
    expect(ids(find(MORE, 'MikroTik hAP ax3'))).toEqual(['mikrotik']);
    expect(ids(find(MORE, 'RB5009'))).toEqual([]);
  });
  it('another brand typed with a model keeps that model off this brand', () => {
    expect(ids(find(MORE, 'cisco C2960X-24PS-L'))).toEqual([]);
  });
  it('a query with no letters or digits is no query', () => {
    expect(words('!!! ¿?')).toEqual([]);
    expect(words('日本')).toEqual([]);
    expect(find(MORE, '!!!')).toHaveLength(MORE.length);
  });
});

describe('guideUrl', () => {
  it('a guide path, with its anchor, hangs off the docs base the core gives', () => {
    expect(guideUrl('http://docs.test/blob/v0.4.0/', 'docs/devices/cisco.md#ewc', 'en')).toBe('http://docs.test/blob/v0.4.0/docs/devices/cisco.md#ewc');
  });
  it('in Spanish, the Spanish copy (same anchors)', () => {
    expect(guideUrl('http://docs.test/blob/v0.4.0/', 'docs/devices/cisco.md#ewc', 'es')).toBe('http://docs.test/blob/v0.4.0/docs/es/devices/cisco.md#ewc');
  });
  it('a bad base gives no link instead of breaking the page (audit 0.4 K9)', () => {
    expect(guideUrl('not a url', 'docs/devices/cisco.md#ewc', 'en')).toBeNull();
    expect(webUrl('javascript:alert(1)')).toBeNull();
    expect(webUrl('nope')).toBeNull();
    expect(webUrl('https://example.invalid/new')).toBe('https://example.invalid/new');
  });
});

// Verification 0.4 VK1, VK2: the patterns mean what Go's path.Match makes them mean (devices.Matches), on the real catalog.
describe('find, on the real contract/devices.yaml', () => {
  const C = YAML.parse(readFileSync('../contract/devices.yaml', 'utf8'));
  const REAL = Object.entries(C.devices).map(([id, d]) => ({ ...(d as object), id, texts: {} })) as unknown as Entry[];
  const first = (q: string) => find(REAL, q)[0]?.id;
  it('punctuation in a pattern is kept: an Easy Smart model is not JetStream', () => {
    for (const m of ['TL-SG108E', 'TL-SG105PE', 'TL-SG1016DE', 'tl-sg108e']) expect(first(m), m).toBe('tplink_easy_smart');
  });
  it('character classes work: Tapo models alone, or with the brand', () => {
    for (const m of ['C210', 'C200', 'C520WS', 'tp-link C210', 'Tapo C210']) expect(first(m), m).toBe('tapo');
  });
  it('the Cisco ones that used to collide still go to Catalyst', () => {
    for (const m of ['C2960X-24PS-L', 'C1000-24T-4G-L']) expect(first(m), m).toBe('cisco_ios');
  });
});

describe('glob, as path.Match', () => {
  const m = (p: string, s: string) => glob(p).test(s.toLowerCase());
  it('classes, ranges, negation and escapes', () => {
    expect(m('C[1-5][0-9][0-9]', 'C210')).toBe(true);
    expect(m('C[1-5][0-9][0-9]', 'C610')).toBe(false);
    expect(m('C[^1]00', 'C200')).toBe(true);
    expect(m('C[^1]00', 'C100')).toBe(false);
    expect(m('A\\*', 'A*')).toBe(true);
    expect(m('A\\*', 'AB')).toBe(false);
  });
  it('punctuation is itself, and * and ? do not cross «/»', () => {
    expect(m('T*G-*', 'TL-SG108E')).toBe(false);
    expect(m('TL-SG1*E', 'TL-SG108E')).toBe(true);
    expect(m('FRITZ!Box *', 'fritzbox 7590')).toBe(false);
    expect(m('a*', 'ab/c')).toBe(false);
    expect(m('a?c', 'abc')).toBe(true);
    expect(m('x.y', 'xzy')).toBe(false);
  });
});

// Verification 0.4 VK1: the same cases the core's devices.Matches passes (contract/device-models.yaml).
describe('find, against the shared vectors', () => {
  const C = YAML.parse(readFileSync('../contract/devices.yaml', 'utf8'));
  const REAL = Object.entries(C.devices).map(([id, d]) => ({ ...(d as object), id, texts: {} })) as unknown as Entry[];
  const V = YAML.parse(readFileSync('../contract/device-models.yaml', 'utf8')) as { cases: { brand?: string; model: string; first: string }[] };
  it('has cases', () => expect(V.cases.length).toBeGreaterThan(10));
  // A case with a brand is the person picking the brand: here, typing it before the model.
  for (const c of V.cases) it(`${c.brand ?? ''} ${c.model} → ${c.first}`, () => expect(find(REAL, c.brand ? `${c.brand} ${c.model}` : c.model)[0]?.id).toBe(c.first));
});
