// casa.yaml (the previous app's format, Spanish keys) → what GET /home/layout answers, built the way the core builds it.
import { readFileSync } from 'node:fs';
import YAML from 'yaml';

export function layout(path) {
  const y = YAML.parse(readFileSync(path, 'utf8'));
  const type = (n) => (n === 'Escalera' ? 'stairs' : n === 'Pasillo' ? 'hallway' : n === 'Terraza' ? 'terrace' : /Garage/.test(n) ? 'garage' : 'room');
  return { lot: y.terreno, floors: y.pisos.map((f) => ({ id: f.id, title: f.titulo, rooms: f.cuartos.map((c) => ({ name: c.nombre, type: type(c.nombre), open: c.estilo === 'punteado' || c.estilo === 'pergola' || /sin techo/.test(c.nota ?? '') || /Garage/.test(c.nombre), polygon: c.poligono, style: c.estilo ?? null, note: c.nota ?? null, label: c.etiqueta ?? null, lying: c.etiqueta_acostado ?? null })), stairs: f.escalera ? { name: f.escalera.nombre, polygon: f.escalera.poligono } : null, entrance: f.entrada ?? null })) };
}
