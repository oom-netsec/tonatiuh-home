// Reads the contract and resolves references. Used by the tests and the simulator.
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import YAML from "yaml";

export const ROOT = fileURLToPath(new URL("../../", import.meta.url));
export const read = (r) => readFileSync(ROOT + r, "utf8");
export const yaml = (r) => YAML.parse(read(r));
export const METHODS = ["get", "post", "put", "patch", "delete"];

export function operations(api) {
  return Object.entries(api.paths).flatMap(([path, p]) => METHODS.filter((m) => p[m]).map((method) => ({ path, method, ...p[method], params: [...(p.parameters || []), ...(p[method].parameters || [])] })));
}

// OpenAPI 3.0 → JSON Schema: `nullable` and references to components.
export function schema(api, s) {
  if (Array.isArray(s)) return s.map((x) => schema(api, x));
  if (!s || typeof s !== "object") return s;
  if (s.$ref) return schema(api, s.$ref.slice(2).split("/").reduce((o, k) => o[k], api));
  const r = Object.fromEntries(Object.entries(s).filter(([k]) => k !== "nullable" && k !== "example").map(([k, v]) => [k, schema(api, v)]));
  return s.nullable ? { anyOf: [r, { type: "null" }] } : r;   // works with allOf too
}

export function goodResponse(op) {   // [status, JSON content | null] of the success response
  const c = Object.keys(op.responses).find((x) => x.startsWith("2"));
  return [Number(c), op.responses[c]?.content?.["application/json"]?.schema || null];
}

export const examples = () => readdirSync(ROOT + "contrato/ejemplos").filter((f) => f.endsWith(".json"));
