// casa.yaml → lo que contesta GET /casa/maqueta, como lo arma el núcleo (contrato 1.8).
import { readFileSync } from 'node:fs';
import YAML from 'yaml';

export function maqueta(ruta) {
  const y = YAML.parse(readFileSync(ruta, 'utf8'));
  const tipo = (n) => (n === 'Escalera' ? 'escalera' : n === 'Pasillo' ? 'pasillo' : n === 'Terraza' ? 'terraza' : /Garage/.test(n) ? 'cochera' : 'cuarto');
  return { terreno: y.terreno, pisos: y.pisos.map((f) => ({ id: f.id, titulo: f.titulo, cuartos: f.cuartos.map((c) => ({ nombre: c.nombre, tipo: tipo(c.nombre), abierto: c.estilo === 'punteado' || c.estilo === 'pergola' || /sin techo/.test(c.nota ?? '') || /Garage/.test(c.nombre), poligono: c.poligono, estilo: c.estilo ?? null, nota: c.nota ?? null, etiqueta: c.etiqueta ?? null, acostado: c.etiqueta_acostado ?? null })), escalera: f.escalera ? { nombre: f.escalera.nombre, poligono: f.escalera.poligono } : null, entrada: f.entrada ?? null })) };
}
