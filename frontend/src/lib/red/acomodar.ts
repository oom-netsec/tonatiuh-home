// ELK corre en su propio trabajador y solo se baja cuando alguien pide acomodar.
import { ALTO, ANCHO, type Borrador } from './diagrama';

export async function acomodar(b: Borrador): Promise<Borrador> {
  const [{ default: ELK }, { default: url }] = await Promise.all([import('elkjs/lib/elk-api.js'), import('elkjs/lib/elk-worker.min.js?url')]);
  const elk = new ELK({ workerFactory: () => new Worker(url) });
  try {
    const pon = new Set(b.nodos.map((n) => n.equipo));
    const hoja = (id: string) => ({ id, width: ANCHO, height: ALTO });
    const r = await elk.layout({
      id: 'raiz',
      layoutOptions: { 'elk.algorithm': 'layered', 'elk.direction': 'RIGHT', 'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.layered.spacing.nodeNodeBetweenLayers': '120', 'elk.spacing.nodeNode': '22', 'elk.spacing.componentComponent': '60', 'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX' },
      children: [
        ...b.grupos.map((g) => ({ id: g.id, children: b.nodos.filter((n) => n.grupo === g.id).map((n) => hoja(n.equipo)), layoutOptions: { 'elk.padding': '[top=64,left=34,bottom=34,right=34]' } })),
        ...b.nodos.filter((n) => !n.grupo).map((n) => hoja(n.equipo)),
      ],
      // De quien da la red hacia quien la usa: el extremo con puerto queda arriba.
      edges: b.enlaces.filter((l) => pon.has(l.a.equipo) && pon.has(l.b.equipo)).map((l) => ({ id: l.id, sources: [l.b.equipo], targets: [l.a.equipo] })),
    });
    const donde = new Map<string, { x: number; y: number; width?: number; height?: number }>();
    for (const c of r.children ?? []) {
      donde.set(c.id, { x: c.x ?? 0, y: c.y ?? 0, width: c.width, height: c.height });
      for (const h of c.children ?? []) donde.set(h.id, { x: (c.x ?? 0) + (h.x ?? 0), y: (c.y ?? 0) + (h.y ?? 0) });
    }
    const red = (v: number) => Math.round(v / 10) * 10;
    return {
      enlaces: b.enlaces,
      nodos: b.nodos.map((n) => { const d = donde.get(n.equipo); return d ? { ...n, x: red(d.x), y: red(d.y) } : n; }),
      grupos: b.grupos.map((g) => { const d = donde.get(g.id); return d && d.width && b.nodos.some((n) => n.grupo === g.id) ? { ...g, x: red(d.x), y: red(d.y), ancho: red(d.width), alto: red(d.height ?? g.alto) } : g; }),
    };
  } finally {
    elk.terminateWorker();
  }
}
