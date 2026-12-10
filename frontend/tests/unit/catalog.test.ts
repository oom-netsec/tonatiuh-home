// Add device: the brand and model finder over the supported-device catalog (contract/devices.yaml).
import { describe, expect, it } from 'vitest';
import { find, guideUrl, type Entry } from '../../src/lib/devices/catalog';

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

describe('guideUrl', () => {
  it('a guide path, with its anchor, hangs off the docs base the core gives', () => {
    expect(guideUrl('http://docs.test/blob/v0.4.0/', 'docs/devices/cisco.md#ewc')).toBe('http://docs.test/blob/v0.4.0/docs/devices/cisco.md#ewc');
  });
});
