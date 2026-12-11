// Audit 0.4 K1: a list field's elements (SNMP switches, cisco-ios's other switches) are asked one by one, each with its own secrets.
import { describe, expect, it } from 'vitest';
import { buildBlock, itemFaults, itemSecrets, rowsOf, rowsValue, type Items } from '../../src/lib/devices/connectors';

const SNMP: Items = {
  fields: [{ name: 'key', label: 'Key', type: 'key', optional: false, reserved: ['switch', 'ewc', 'modem', 'tplink', 'dvr', 'other'] }, { name: 'host', label: 'IP', type: 'ip', optional: false }, { name: 'port', label: 'Port', type: 'port', optional: true },
    { name: 'version', label: 'Version', type: 'choice', choices: ['v3', 'v2c'], default: 'v3', optional: true }, { name: 'privacy', label: 'Privacy', type: 'choice', choices: ['aes', 'des'], default: 'aes', optional: true, when: { version: 'v3' } }],
  secrets: [{ name: 'SNMP_{KEY}_USER', label: 'User', when: { version: 'v3' } }, { name: 'SNMP_{KEY}_AUTH', label: 'Auth', when: { version: 'v3' } }, { name: 'SNMP_{KEY}_PRIV', label: 'Priv', when: { version: 'v3' } }, { name: 'SNMP_{KEY}_COMMUNITY', label: 'Community', when: { version: 'v2c' } }],
};
const type = { fields: [{ name: 'snmp.devices', label: '', type: 'list', optional: false, items: SNMP }], secrets: [] } as never;

describe('list elements', () => {
  it('a row goes out with what applies: privacy only on v3, port as a number, nothing empty', () => {
    expect(JSON.parse(rowsValue(SNMP, [{ key: 'core-2', host: '192.0.2.5', port: '1161', version: 'v3', privacy: 'des' }, { key: 'old', host: '192.0.2.6', port: '', version: 'v2c', privacy: 'aes' }]))).toEqual([
      { key: 'core-2', host: '192.0.2.5', port: 1161, version: 'v3', privacy: 'des' }, { key: 'old', host: '192.0.2.6', version: 'v2c' }]);
    expect(rowsOf('[{"key":"a","host":"192.0.2.1","port":161}]')).toEqual([{ key: 'a', host: '192.0.2.1', port: '161' }]);
    expect(rowsOf('')).toEqual([]);
  });
  it('each row asks its secrets, named with its key: v3 the three, v2c the community', () => {
    expect(itemSecrets(SNMP, [{ key: 'core-2', host: '' }]).map((s) => s.name)).toEqual(['SNMP_CORE_2_USER', 'SNMP_CORE_2_AUTH', 'SNMP_CORE_2_PRIV']);
    expect(itemSecrets(SNMP, [{ key: 'old', version: 'v2c' }]).map((s) => s.name)).toEqual(['SNMP_OLD_COMMUNITY']);
    expect(itemSecrets(SNMP, [{ key: '', host: '192.0.2.1' }])).toEqual([]); // no key yet: no name to give them
  });
  it('says what is wrong per row: key shape, repeated or reserved, IP, port', () => {
    expect(itemFaults(SNMP, [{ key: 'core-2', host: '192.0.2.5' }])).toEqual([]);
    expect(itemFaults(SNMP, [{ key: 'Core', host: '192.0.2.5' }, { key: 'a', host: '192.0.2.500', port: '0' }, { key: 'a', host: '192.0.2.7' }, { key: 'switch', host: '192.0.2.8' }, { key: '', host: '' }])).toEqual([
      [0, 'key', 'key'], [1, 'host', 'ip'], [1, 'port', 'port'], [2, 'key', 'key'], [3, 'key', 'key'], [4, 'key', 'missing'], [4, 'host', 'missing']]);
    expect(itemFaults(SNMP, Array.from({ length: 9 }, (_, i) => ({ key: `s${i}`, host: '192.0.2.1' })))).toContainEqual([8, 'key', 'tooMany']);
  });
  it('the block carries each row\'s secrets that were typed or removed, and no other', () => {
    const rows = rowsValue(SNMP, [{ key: 'core-2', host: '192.0.2.5' }, { key: 'old', host: '192.0.2.6', version: 'v2c' }]);
    const b = buildBlock(type, { 'snmp.devices': rows }, { SNMP_CORE_2_USER: 'ro', SNMP_CORE_2_AUTH: '', SNMP_OLD_COMMUNITY: null, SNMP_GONE_USER: 'x' });
    expect(b.secrets).toEqual({ SNMP_CORE_2_USER: 'ro', SNMP_OLD_COMMUNITY: null });
    expect(b.fields['snmp.devices']).toEqual([{ key: 'core-2', host: '192.0.2.5' }, { key: 'old', host: '192.0.2.6', version: 'v2c' }]);
  });
});

// Verification 0.4 VK8: the destination is judged per row (key + host + port + version; privacy is not a destination).
describe('per-row destination', async () => {
  const { rowKept, otherDestination } = await import('../../src/lib/devices/connectors');
  const saved = [{ key: 'core-2', host: '192.0.2.5' }, { key: 'old', host: '192.0.2.6', port: 1161, version: 'v2c' }];
  it('a row with the same key, host, port and version keeps its saved secrets', () => {
    expect(rowKept(SNMP, { key: 'core-2', host: '192.0.2.5' }, saved)).toBe(true);
    expect(rowKept(SNMP, { key: 'core-2', host: '192.0.2.5', version: 'v3', privacy: 'des' }, saved)).toBe(true); // v3 is the default; privacy does not count
    expect(rowKept(SNMP, { key: 'old', host: '192.0.2.6', port: '1161', version: 'v2c' }, saved)).toBe(true);
  });
  it('a new key, or one that now points elsewhere, asks for its secrets', () => {
    expect(rowKept(SNMP, { key: 'new', host: '192.0.2.7' }, saved)).toBe(false);
    expect(rowKept(SNMP, { key: 'core-2', host: '192.0.2.9' }, saved)).toBe(false);
    expect(rowKept(SNMP, { key: 'old', host: '192.0.2.6', port: '161', version: 'v2c' }, saved)).toBe(false);
    expect(rowKept(SNMP, { key: 'old', host: '192.0.2.6', port: '1161' }, saved)).toBe(false); // v2c → v3
    expect(rowKept(SNMP, { key: 'core-2', host: '192.0.2.5' }, undefined)).toBe(false);
  });
  it('a list with items is not a whole-block destination any more: adding a switch leaves the fixed secrets alone', () => {
    const t = { fields: [{ name: 'snmp.devices', label: '', type: 'list', optional: false, items: SNMP }] } as never;
    expect(otherDestination(t, { 'snmp.devices': rowsValue(SNMP, [...saved.map((r) => Object.fromEntries(Object.entries(r).map(([k, v]) => [k, String(v)]))), { key: 'new', host: '192.0.2.7' }]) }, { 'snmp.devices': saved })).toBe(false);
  });
});

describe('reserved keys come from the core (verification 0.4 VK5)', async () => {
  const { itemFaults } = await import('../../src/lib/devices/connectors');
  it('«wifi» is a fine key; «ewc» is not, because the core says so', () => {
    expect(itemFaults(SNMP, [{ key: 'wifi', host: '192.0.2.5' }])).toEqual([]);
    expect(itemFaults(SNMP, [{ key: 'ewc', host: '192.0.2.5' }])).toEqual([[0, 'key', 'key']]);
  });
});

describe('per-row destination, cisco-ios switches (key + host + port)', async () => {
  const { rowKept } = await import('../../src/lib/devices/connectors');
  const SW: Items = { fields: [{ name: 'key', label: 'Key', type: 'key', optional: false }, { name: 'host', label: 'IP', type: 'ip', optional: false }, { name: 'port', label: 'Port', type: 'port', optional: true }], secrets: [{ name: 'SW_{KEY}_USER', label: 'User' }] };
  it('same key, host and port keep; another port does not', () => {
    expect(rowKept(SW, { key: 'rack', host: '192.0.2.5' }, [{ key: 'rack', host: '192.0.2.5' }])).toBe(true);
    expect(rowKept(SW, { key: 'rack', host: '192.0.2.5', port: '1161' }, [{ key: 'rack', host: '192.0.2.5' }])).toBe(false);
  });
});
