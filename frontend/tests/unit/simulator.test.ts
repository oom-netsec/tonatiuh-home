import { readFileSync } from 'node:fs';
import Ajv from 'ajv';
import formats from 'ajv-formats';
import { describe, expect, it } from 'vitest';
import YAML from 'yaml';
import { create, ops } from '../../simulator/server.mjs';

const api = YAML.parse(readFileSync('../contract/openapi.yaml', 'utf8'));
// OpenAPI 3.0 → JSON Schema: references and `nullable`
function schema(s: any): any {
  if (Array.isArray(s)) return s.map(schema);
  if (!s || typeof s !== 'object') return s;
  if (s.$ref) return schema(s.$ref.slice(2).split('/').reduce((or: any, k: string) => or[k], api));
  const r: any = Object.fromEntries(Object.entries(s).filter(([k]) => k !== 'nullable' && k !== 'example').map(([k, v]) => [k, schema(v)]));
  return s.nullable ? { anyOf: [r, { type: 'null' }] } : r;
}
const ajv = new Ajv({ strict: false, allErrors: true });
formats(ajv);

describe('el simulador cumple el contrato', () => {
  const { handlers } = create() as any;
  const q = new URLSearchParams({ template: 'pc', port: 'Gi0/9', action: 'bounce', type: 'once', date: '2026-12-24', hour: '04:00', old: '0197a000-0000-7000-8000-000000000014', mac: '00:00:5e:00:53:5a', a: '20261122-120004', b: 'now', when: '2026-11-29T12:00:00Z', q: 'cámara', backup: '20261129-120003' });
  const p = { month: '2026-11', scheduledChange: '0197a000-0000-7000-8000-000000000921', panel: '0197a000-0000-7000-8000-000000000931', device: '0197a000-0000-7000-8000-000000000016', port: 'Gi0/9', key: 'sw.cpu', camera: 'cam-1-x7', backup: '20261129-120003', mac: '00:00:5e:00:53:5a' };
  for (const op of ops.filter((or: any) => or.m === 'GET' && handlers[or.operationId] && !['actionState', 'planState', 'wifiBlockChange'].includes(or.operationId))) {
    it(op.operationId, async () => {
      const s = op.responses['200']?.content?.['application/json']?.schema;
      const qq = op.operationId === 'comparePorts' ? new URLSearchParams({ backup: '20261129-120003', a: 'Gi0/1', b: 'Gi0/9' }) : q;
      const pp = op.operationId === 'agent' ? { ...p, device: '0197a000-0000-7000-8000-000000000007' } : p; // the one that already has an agent
      const d = JSON.parse(JSON.stringify(await handlers[op.operationId]({ p: pp, q: qq, b: {}, sess: { role: 'admin' } })));
      const v = ajv.compile(schema(s));
      expect(v(d), JSON.stringify(v.errors?.slice(0, 4))).toBe(true);
    });
  }
  it('la calidad de los clientes del simulador sigue la regla de 1.17: la peor de RSSI y SNR', async () => {
    const order = ['bad', 'regular', 'good'], de = (v: number | null, b: number, r: number) => (v == null ? null : v >= b ? 'good' : v >= r ? 'regular' : 'bad');
    for (const c of handlers.wifiClients({ p: {}, q: new URLSearchParams(), b: {}, sess: { role: 'admin' } }) as { rssi: number | null; snr: number | null; quality: string | null }[]) {
      const l = [de(c.rssi, -67, -75), de(c.snr, 25, 15)].filter(Boolean) as string[];
      expect(c.quality).toBe(l.length ? l.sort((a, b) => order.indexOf(a) - order.indexOf(b))[0] : null);
    }
  });
  it('ficha Wi-Fi: la del controlador, la del TP-Link y la de la pared cumplen FichaWifi; la pared sin IP, VLAN, autenticación ni historia; calidad con la peor', async () => {
    const sim = create() as any, shape = ajv.compile(schema({ $ref: '#/components/schemas/WifiClientDetail' }));
    sim.setTplink(true);
    const de = (mac: string, role = 'admin') => JSON.parse(JSON.stringify(sim.handlers.wifiClientDetail({ p: { mac }, q: new URLSearchParams(), b: {}, sess: { role } })));
    const tablet = de('00:00:5e:00:53:18'), wall = de('00:00:5e:00:53:18', 'wall'), tp = de('00:00:5e:00:53:a1');
    for (const x of [tablet, wall, tp]) expect(shape(x), JSON.stringify(shape.errors?.slice(0, 3))).toBe(true);
    expect(tablet.connection).toBe('wifi');
    const order = ['bad', 'regular', 'good'], c = tablet.now.quality;
    expect(c.level).toBe([c.byRssi, c.bySnr].filter(Boolean).sort((a: string, b: string) => order.indexOf(a) - order.indexOf(b))[0]);
    expect([wall.now.ip, wall.now.vlan, wall.now.authentication, wall.history]).toEqual([null, null, null, null]);
    const q = new URLSearchParams({ when: new Date().toISOString() }), wall2 = { p: {}, q, b: {}, sess: { role: 'wall' } };
    for (const l of [sim.handlers.wifiClients(wall2), sim.handlers.unidentified(wall2), sim.handlers.snapshot(wall2).clients]) expect(l.every((c: { ip: unknown }) => c.ip === null)).toBe(true); // the wall sees no IP in the lists
    expect([tablet.blockable, tp.blockable]).toEqual([true, false]); // 1.19: only the controller's are blocked
    expect(tp).toMatchObject({ connection: 'tplink', now: { ap: 'TP-Link', rssi: null, quality: { level: null } }, tplink: { rssi: null, note: 'El TP-Link no da la señal', texts: { note: { key: 'tplink.no_signal' } } } });
  });
  it('importar aplica de verdad: lo nuevo entra, lo que cambia se pone y lo que quita se retira', async () => {
    const sim = create() as any, m = sim.handlers, sess = { role: 'admin', user: 'admin' }, q0 = new URLSearchParams();
    const a = JSON.parse(JSON.stringify(await m.export({ p: {}, q: q0, b: {}, sess })));
    const exits = a.data.devices.pop(), changes = a.data.devices[0];
    changes.name = 'Renombrado al importar';
    a.data.devices.push({ ...a.data.devices[1], id: '0197a000-0000-7000-8000-00000000f0f0', name: 'Nuevo importado', interfaces: [] });
    const s0 = await m.simulateImport({ p: {}, q: q0, b: a, sess });
    await m.import({ p: {}, q: q0, b: { fingerprint: s0.fingerprint, file: a, scheduledChanges: false }, sess });
    const l = (await m.listDevices({ p: {}, q: new URLSearchParams({ limit: '500' }), b: {}, sess })).data as { id: string; name: string; stage: string }[];
    expect(l.find((x) => x.id === changes.id)?.name).toBe('Renombrado al importar');
    expect(l.some((x) => x.name === 'Nuevo importado')).toBe(true);
    const ret = (await m.listDevices({ p: {}, q: new URLSearchParams({ limit: '500', stage: 'retired' }), b: {}, sess })).data as { id: string }[];
    expect(ret.some((x) => x.id === exits.id)).toBe(true);
  });
  it('importar: el simulacro de lo exportado no cambia nada; uno con una MAC ajena choca; aplicar pide la huella del simulacro', async () => {
    const shape = (n: string) => ajv.compile(schema({ $ref: `#/components/schemas/${n}` }));
    const sess = { role: 'admin', user: 'admin' };
    const a = JSON.parse(JSON.stringify(await handlers.export({ p: {}, q, b: {}, sess })));
    const same = await handlers.simulateImport({ p: {}, q: new URLSearchParams(), b: a, sess });
    expect(shape('ImportDryRun')(same)).toBe(true);
    expect([same.adds, same.changes, same.removes, same.conflicts]).toEqual([[], [], [], []]);
    const other = a.data.devices.find((x: any) => x.interfaces.length);
    a.data.devices.push({ ...other, id: '0197a000-0000-7000-8000-00000000f001', name: 'Copia' });
    const collides = await handlers.simulateImport({ p: {}, q: new URLSearchParams(), b: a, sess });
    expect(shape('ImportDryRun')(collides)).toBe(true);
    expect(collides.adds.map((x: any) => x.name)).toEqual(['Copia']);
    expect(collides.conflicts[0]).toMatchObject({ object: 'device', fields: ['interfaces.mac'], texts: { message: { key: 'import.conflict.mac' } } });
    const failure = async (f: () => unknown) => { try { await f(); } catch (x: any) { return [x.c, x.code]; } return null; };
    expect(await failure(() => handlers.import({ p: {}, q, b: { fingerprint: collides.fingerprint, file: a }, sess }))).toEqual([409, 'conflict']);
    a.data.devices.pop();
    expect(await failure(() => handlers.import({ p: {}, q, b: { fingerprint: collides.fingerprint, file: a }, sess }))).toEqual([409, 'change']);
    // The scheduled-changes flag goes in the dry run and enters the fingerprint (contract 1.15, e30e564).
    expect(same.withScheduledChanges).toBe(false);
    const withIt = await handlers.simulateImport({ p: {}, q: new URLSearchParams({ scheduledChanges: 'true' }), b: a, sess });
    expect(shape('ImportDryRun')(withIt)).toBe(true);
    expect(withIt.withScheduledChanges).toBe(true);
    expect(withIt.fingerprint).not.toBe(same.fingerprint);
    expect(await failure(() => handlers.import({ p: {}, q, b: { fingerprint: same.fingerprint, file: a, scheduledChanges: true }, sess }))).toEqual([409, 'change']);
    const done = await handlers.import({ p: {}, q, b: { fingerprint: withIt.fingerprint, file: a, scheduledChanges: true }, sess });
    expect(shape('ImportResult')(done)).toBe(true);
    expect(done.scheduledChanges).toBe(withIt.scheduledChanges);
    expect(await failure(() => handlers.simulateImport({ p: {}, q, b: { format: 3 }, sess }))).toEqual([409, 'newer']);
    expect(await failure(() => handlers.simulateImport({ p: {}, q, b: { format: 2 }, sess }))).toEqual([400, 'format']);
  });
  it('no trae datos reales: solo IP y MAC de documentación', () => {
    const t = readFileSync('simulator/data.mjs', 'utf8') + readFileSync('simulator/server.mjs', 'utf8');
    for (const ip of t.match(/\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b/g) ?? []) expect(/^(192\.0\.2\.|255\.|127\.0\.0\.1|1\.3\.6\.1)/.test(ip), ip).toBe(true);
    for (const m of t.match(/\b([0-9a-f]{2}:){5}[0-9a-f]{2}\b/gi) ?? []) expect(m.toLowerCase().startsWith('00:00:5e:00:53:'), m).toBe(true);
  });
});

describe('primer arranque (contrato 0.1)', () => {
  it('código malo, tope al quinto y, ya hecho, nada', async () => {
    const { server } = create() as any;
    await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
    const base = `http://127.0.0.1:${server.address().port}`;
    const post = async (r: string, b: object) => { const x = await fetch(`${base}${r}`, { method: 'POST', body: JSON.stringify(b) }); return [x.status, x.status === 204 ? null : await x.json()] as const; };
    try {
      expect((await (await fetch(`${base}/api/v1/first-run`)).json()).pending).toBe(false);
      await post('/__sim', { firstRun: true });
      expect((await post('/api/v1/first-run/claim', { code: 'ZZZZ9999' }))[0]).toBe(401);
      const [c, b] = await post('/api/v1/first-run/claim', { code: 'abcd2345' });
      expect(c).toBe(200);
      const end = { token: b.token, language: 'es', admin: { user: 'home', password: 'long-a-password' }, pin: '246810', speed: true };
      expect((await post('/api/v1/first-run/finish', { ...end, token: 'x'.repeat(48) }))[0]).toBe(401);
      expect((await post('/api/v1/first-run/finish', { ...end, pin: '123' }))[0]).toBe(400);
      expect((await post('/api/v1/first-run/finish', end))[0]).toBe(204);
      expect((await (await fetch(`${base}/api/v1/first-run`)).json()).pending).toBe(false);
      expect((await post('/api/v1/first-run/claim', { code: 'ABCD2345' }))[0]).toBe(404);
      await post('/__sim', { firstRun: true });
      for (let i = 0; i < 5; i++) await post('/api/v1/first-run/claim', { code: 'ZZZZ9999' });
      expect(await post('/api/v1/first-run/claim', { code: 'ABCD2345' })).toMatchObject([429, { code: 'limit' }]);
    } finally { server.closeAllConnections(); server.close(); }
  });
});
