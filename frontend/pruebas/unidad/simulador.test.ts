import { readFileSync } from 'node:fs';
import Ajv from 'ajv';
import formatos from 'ajv-formats';
import { describe, expect, it } from 'vitest';
import YAML from 'yaml';
import { crear, ops } from '../../simulador/servidor.mjs';

const api = YAML.parse(readFileSync('../contrato/openapi.yaml', 'utf8'));
// OpenAPI 3.0 → JSON Schema: referencias y `nullable`
function esquema(s: any): any {
  if (Array.isArray(s)) return s.map(esquema);
  if (!s || typeof s !== 'object') return s;
  if (s.$ref) return esquema(s.$ref.slice(2).split('/').reduce((o: any, k: string) => o[k], api));
  const r: any = Object.fromEntries(Object.entries(s).filter(([k]) => k !== 'nullable' && k !== 'example').map(([k, v]) => [k, esquema(v)]));
  return s.nullable ? { anyOf: [r, { type: 'null' }] } : r;
}
const ajv = new Ajv({ strict: false, allErrors: true });
formatos(ajv);

describe('el simulador cumple el contrato', () => {
  const { manejadores } = crear() as any;
  const q = new URLSearchParams({ plantilla: 'pc', puerto: 'Gi0/9', accion: 'bounce', tipo: 'una', fecha: '2026-12-24', hora: '04:00', viejo: '0197a000-0000-7000-8000-000000000014', mac: '00:00:5e:00:53:5a', a: '20261122-120004', b: 'ahora', cuando: '2026-11-29T12:00:00Z', q: 'cámara', respaldo: '20261129-120003' });
  const p = { mes: '2026-11', programada: '0197a000-0000-7000-8000-000000000921', panel: '0197a000-0000-7000-8000-000000000931', equipo: '0197a000-0000-7000-8000-000000000016', puerto: 'Gi0/9', clave: 'sw.cpu', camara: 'cam-1-x7', respaldo: '20261129-120003', mac: '00:00:5e:00:53:5a' };
  for (const op of ops.filter((o: any) => o.m === 'GET' && manejadores[o.operationId] && !['accionEstado', 'planEstado', 'cambioBloqueoWifi'].includes(o.operationId))) {
    it(op.operationId, async () => {
      const s = op.responses['200']?.content?.['application/json']?.schema;
      const qq = op.operationId === 'compararPuertos' ? new URLSearchParams({ respaldo: '20261129-120003', a: 'Gi0/1', b: 'Gi0/9' }) : q;
      const pp = op.operationId === 'agente' ? { ...p, equipo: '0197a000-0000-7000-8000-000000000007' } : p; // el que ya tiene agente
      const d = JSON.parse(JSON.stringify(await manejadores[op.operationId]({ p: pp, q: qq, b: {}, ses: { rol: 'admin' } })));
      const v = ajv.compile(esquema(s));
      expect(v(d), JSON.stringify(v.errors?.slice(0, 4))).toBe(true);
    });
  }
  it('la calidad de los clientes del simulador sigue la regla de 1.17: la peor de RSSI y SNR', async () => {
    const orden = ['mala', 'regular', 'buena'], de = (v: number | null, b: number, r: number) => (v == null ? null : v >= b ? 'buena' : v >= r ? 'regular' : 'mala');
    for (const c of manejadores.clientesWifi({ p: {}, q: new URLSearchParams(), b: {}, ses: { rol: 'admin' } }) as { rssi: number | null; snr: number | null; calidad: string | null }[]) {
      const l = [de(c.rssi, -67, -75), de(c.snr, 25, 15)].filter(Boolean) as string[];
      expect(c.calidad).toBe(l.length ? l.sort((a, b) => orden.indexOf(a) - orden.indexOf(b))[0] : null);
    }
  });
  it('ficha Wi-Fi (1.17): la del controlador, la del TP-Link y la de la pared cumplen FichaWifi; la pared sin IP, VLAN, autenticación ni historia; calidad con la peor', async () => {
    const sim = crear() as any, forma = ajv.compile(esquema({ $ref: '#/components/schemas/FichaWifi' }));
    sim.ponerTplink(true);
    const de = (mac: string, rol = 'admin') => JSON.parse(JSON.stringify(sim.manejadores.fichaWifi({ p: { mac }, q: new URLSearchParams(), b: {}, ses: { rol } })));
    const ipad = de('00:00:5e:00:53:18'), pared = de('00:00:5e:00:53:18', 'pared'), tp = de('00:00:5e:00:53:a1');
    for (const x of [ipad, pared, tp]) expect(forma(x), JSON.stringify(forma.errors?.slice(0, 3))).toBe(true);
    expect(ipad.conexion).toBe('wifi');
    const orden = ['mala', 'regular', 'buena'], c = ipad.ahora.calidad;
    expect(c.nivel).toBe([c.porRssi, c.porSnr].filter(Boolean).sort((a: string, b: string) => orden.indexOf(a) - orden.indexOf(b))[0]);
    expect([pared.ahora.ip, pared.ahora.vlan, pared.ahora.autenticacion, pared.historia]).toEqual([null, null, null, null]);
    const q = new URLSearchParams({ cuando: new Date().toISOString() }), pared2 = { p: {}, q, b: {}, ses: { rol: 'pared' } };
    for (const l of [sim.manejadores.clientesWifi(pared2), sim.manejadores.sinIdentificar(pared2), sim.manejadores.foto(pared2).clientes]) expect(l.every((c: { ip: unknown }) => c.ip === null)).toBe(true); // la pared no ve IP en las listas
    expect([ipad.bloqueable, tp.bloqueable]).toEqual([true, false]); // 1.19: solo lo del controlador se bloquea
    expect(tp).toMatchObject({ conexion: 'tplink', ahora: { ap: 'TP-Link estudio', rssi: null, calidad: { nivel: null } }, tplink: { rssi: null, nota: 'El TP-Link no da la señal', textos: { nota: { clave: 'tplink.sin_senal' } } } });
  });
  it('importar aplica de verdad: lo nuevo entra, lo que cambia se pone y lo que quita se retira', async () => {
    const sim = crear() as any, m = sim.manejadores, ses = { rol: 'admin', usuario: 'admin' }, q0 = new URLSearchParams();
    const a = JSON.parse(JSON.stringify(await m.exportar({ p: {}, q: q0, b: {}, ses })));
    const sale = a.datos.equipos.pop(), cambia = a.datos.equipos[0];
    cambia.nombre = 'Renombrado al importar';
    a.datos.equipos.push({ ...a.datos.equipos[1], id: '0197a000-0000-7000-8000-00000000f0f0', nombre: 'Nuevo importado', interfaces: [] });
    const s0 = await m.simularImportacion({ p: {}, q: q0, b: a, ses });
    await m.importar({ p: {}, q: q0, b: { huella: s0.huella, archivo: a, programadas: false }, ses });
    const l = (await m.listarEquipos({ p: {}, q: new URLSearchParams({ limite: '500' }), b: {}, ses })).datos as { id: string; nombre: string; etapa: string }[];
    expect(l.find((x) => x.id === cambia.id)?.nombre).toBe('Renombrado al importar');
    expect(l.some((x) => x.nombre === 'Nuevo importado')).toBe(true);
    const ret = (await m.listarEquipos({ p: {}, q: new URLSearchParams({ limite: '500', etapa: 'retirado' }), b: {}, ses })).datos as { id: string }[];
    expect(ret.some((x) => x.id === sale.id)).toBe(true);
  });
  it('importar: el simulacro de lo exportado no cambia nada; uno con una MAC ajena choca; aplicar pide la huella del simulacro', async () => {
    const forma = (n: string) => ajv.compile(esquema({ $ref: `#/components/schemas/${n}` }));
    const ses = { rol: 'admin', usuario: 'admin' };
    const a = JSON.parse(JSON.stringify(await manejadores.exportar({ p: {}, q, b: {}, ses })));
    const igual = await manejadores.simularImportacion({ p: {}, q: new URLSearchParams(), b: a, ses });
    expect(forma('SimulacroImportacion')(igual)).toBe(true);
    expect([igual.agrega, igual.cambia, igual.quita, igual.conflictos]).toEqual([[], [], [], []]);
    const otro = a.datos.equipos.find((x: any) => x.interfaces.length);
    a.datos.equipos.push({ ...otro, id: '0197a000-0000-7000-8000-00000000f001', nombre: 'Copia' });
    const choca = await manejadores.simularImportacion({ p: {}, q: new URLSearchParams(), b: a, ses });
    expect(forma('SimulacroImportacion')(choca)).toBe(true);
    expect(choca.agrega.map((x: any) => x.nombre)).toEqual(['Copia']);
    expect(choca.conflictos[0]).toMatchObject({ objeto: 'equipo', campos: ['interfaces.mac'], textos: { mensaje: { clave: 'importar.conflicto.mac' } } });
    const falla = async (f: () => unknown) => { try { await f(); } catch (x: any) { return [x.c, x.codigo]; } return null; };
    expect(await falla(() => manejadores.importar({ p: {}, q, b: { huella: choca.huella, archivo: a }, ses }))).toEqual([409, 'conflicto']);
    a.datos.equipos.pop();
    expect(await falla(() => manejadores.importar({ p: {}, q, b: { huella: choca.huella, archivo: a }, ses }))).toEqual([409, 'cambio']);
    // La bandera de programadas va en el simulacro y entra en la huella (contrato 1.15, e30e564).
    expect(igual.conProgramadas).toBe(false);
    const con = await manejadores.simularImportacion({ p: {}, q: new URLSearchParams({ programadas: 'true' }), b: a, ses });
    expect(forma('SimulacroImportacion')(con)).toBe(true);
    expect(con.conProgramadas).toBe(true);
    expect(con.huella).not.toBe(igual.huella);
    expect(await falla(() => manejadores.importar({ p: {}, q, b: { huella: igual.huella, archivo: a, programadas: true }, ses }))).toEqual([409, 'cambio']);
    const hecho = await manejadores.importar({ p: {}, q, b: { huella: con.huella, archivo: a, programadas: true }, ses });
    expect(forma('ImportacionHecha')(hecho)).toBe(true);
    expect(hecho.programadas).toBe(con.programadas);
    expect(await falla(() => manejadores.simularImportacion({ p: {}, q, b: { formato: 2 }, ses }))).toEqual([409, 'mas_nueva']);
    expect(await falla(() => manejadores.simularImportacion({ p: {}, q, b: { formato: 1 }, ses }))).toEqual([400, 'formato']);
  });
  it('no trae datos reales: solo IP y MAC de documentación', () => {
    const t = readFileSync('simulador/datos.mjs', 'utf8') + readFileSync('simulador/servidor.mjs', 'utf8');
    for (const ip of t.match(/\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b/g) ?? []) expect(/^(192\.0\.2\.|255\.|127\.0\.0\.1|1\.3\.6\.1)/.test(ip), ip).toBe(true);
    for (const m of t.match(/\b([0-9a-f]{2}:){5}[0-9a-f]{2}\b/gi) ?? []) expect(m.toLowerCase().startsWith('00:00:5e:00:53:'), m).toBe(true);
  });
});

describe('primer arranque (contrato 0.1)', () => {
  it('código malo, tope al quinto y, ya hecho, nada', async () => {
    const { servidor } = crear() as any;
    await new Promise<void>((ok) => servidor.listen(0, '127.0.0.1', ok));
    const base = `http://127.0.0.1:${servidor.address().port}`;
    const post = async (r: string, b: object) => { const x = await fetch(`${base}${r}`, { method: 'POST', body: JSON.stringify(b) }); return [x.status, x.status === 204 ? null : await x.json()] as const; };
    try {
      expect((await (await fetch(`${base}/api/v1/primer-arranque`)).json()).pendiente).toBe(false);
      await post('/__sim', { primerArranque: true });
      expect((await post('/api/v1/primer-arranque/reclamar', { codigo: 'ZZZZ9999' }))[0]).toBe(401);
      const [c, b] = await post('/api/v1/primer-arranque/reclamar', { codigo: 'abcd2345' });
      expect(c).toBe(200);
      const fin = { ficha: b.ficha, idioma: 'es', admin: { usuario: 'casa', contrasena: 'una-contrasena-larga' }, pin: '246810', velocidad: true };
      expect((await post('/api/v1/primer-arranque/terminar', { ...fin, ficha: 'x'.repeat(48) }))[0]).toBe(401);
      expect((await post('/api/v1/primer-arranque/terminar', { ...fin, pin: '123' }))[0]).toBe(400);
      expect((await post('/api/v1/primer-arranque/terminar', fin))[0]).toBe(204);
      expect((await (await fetch(`${base}/api/v1/primer-arranque`)).json()).pendiente).toBe(false);
      expect((await post('/api/v1/primer-arranque/reclamar', { codigo: 'ABCD2345' }))[0]).toBe(404);
      await post('/__sim', { primerArranque: true });
      for (let i = 0; i < 5; i++) await post('/api/v1/primer-arranque/reclamar', { codigo: 'ZZZZ9999' });
      expect(await post('/api/v1/primer-arranque/reclamar', { codigo: 'ABCD2345' })).toMatchObject([429, { codigo: 'tope' }]);
    } finally { servidor.closeAllConnections(); servidor.close(); }
  });
});
