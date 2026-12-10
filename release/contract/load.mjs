// Lee el contrato y resuelve referencias. Lo usan las pruebas y el simulador.
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import YAML from "yaml";

export const RAIZ = fileURLToPath(new URL("../../", import.meta.url));
export const leer = (r) => readFileSync(RAIZ + r, "utf8");
export const yaml = (r) => YAML.parse(leer(r));
export const METODOS = ["get", "post", "put", "patch", "delete"];

export function operaciones(api) {
  return Object.entries(api.paths).flatMap(([ruta, p]) => METODOS.filter((m) => p[m]).map((metodo) => ({ ruta, metodo, ...p[metodo], params: [...(p.parameters || []), ...(p[metodo].parameters || [])] })));
}

// OpenAPI 3.0 → JSON Schema: `nullable` y referencias a componentes.
export function esquema(api, s) {
  if (Array.isArray(s)) return s.map((x) => esquema(api, x));
  if (!s || typeof s !== "object") return s;
  if (s.$ref) return esquema(api, s.$ref.slice(2).split("/").reduce((o, k) => o[k], api));
  const r = Object.fromEntries(Object.entries(s).filter(([k]) => k !== "nullable" && k !== "example").map(([k, v]) => [k, esquema(api, v)]));
  return s.nullable ? { anyOf: [r, { type: "null" }] } : r;   // vale también con allOf
}

export function respuesta(op) {   // [código, contenido JSON | null] de la respuesta buena
  const c = Object.keys(op.responses).find((x) => x.startsWith("2"));
  return [Number(c), op.responses[c]?.content?.["application/json"]?.schema || null];
}

export const ejemplos = () => readdirSync(RAIZ + "contrato/ejemplos").filter((f) => f.endsWith(".json"));
