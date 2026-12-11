// ELK runs in its own worker and is only downloaded when someone asks to arrange.
import { HEIGHT, WIDTH, type Draft } from './diagram';

export async function arrange(b: Draft): Promise<Draft> {
  const [{ default: ELK }, { default: url }] = await Promise.all([import('elkjs/lib/elk-api.js'), import('elkjs/lib/elk-worker.min.js?url')]);
  const elk = new ELK({ workerFactory: () => new Worker(url) });
  try {
    const put = new Set(b.nodes.map((n) => n.device));
    const sheet = (id: string) => ({ id, width: WIDTH, height: HEIGHT });
    const r = await elk.layout({
      id: 'root',
      layoutOptions: { 'elk.algorithm': 'layered', 'elk.direction': 'RIGHT', 'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.layered.spacing.nodeNodeBetweenLayers': '120', 'elk.spacing.nodeNode': '22', 'elk.spacing.componentComponent': '60', 'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX' },
      children: [
        ...b.groups.map((g) => ({ id: g.id, children: b.nodes.filter((n) => n.group === g.id).map((n) => sheet(n.device)), layoutOptions: { 'elk.padding': '[top=64,left=34,bottom=34,right=34]' } })),
        ...b.nodes.filter((n) => !n.group).map((n) => sheet(n.device)),
      ],
      // From whoever provides the network to whoever uses it: the end with a port goes on top.
      edges: b.links.filter((l) => put.has(l.a.device) && put.has(l.b.device)).map((l) => ({ id: l.id, sources: [l.b.device], targets: [l.a.device] })),
    });
    const where = new Map<string, { x: number; y: number; width?: number; height?: number }>();
    for (const c of r.children ?? []) {
      where.set(c.id, { x: c.x ?? 0, y: c.y ?? 0, width: c.width, height: c.height });
      for (const h of c.children ?? []) where.set(h.id, { x: (c.x ?? 0) + (h.x ?? 0), y: (c.y ?? 0) + (h.y ?? 0) });
    }
    const snap = (v: number) => Math.round(v / 10) * 10;
    return {
      links: b.links,
      nodes: b.nodes.map((n) => { const d = where.get(n.device); return d ? { ...n, x: snap(d.x), y: snap(d.y) } : n; }),
      groups: b.groups.map((g) => { const d = where.get(g.id); return d && d.width && b.nodes.some((n) => n.group === g.id) ? { ...g, x: snap(d.x), y: snap(d.y), width: snap(d.width), height: snap(d.height ?? g.height) } : g; }),
    };
  } finally {
    elk.terminateWorker();
  }
}
