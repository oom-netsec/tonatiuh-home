// A simulated API built from the contract's examples: the frontend moves on without a backend. It honours roles and the PIN.
// Users: «admin» or «lector» with any password. PORT (PUERTO also works; 4010 if neither is given).
import { createServer } from "node:http";
import { randomUUID } from "node:crypto";
import { read, operations, goodResponse, yaml } from "./load.mjs";

const api = yaml("contrato/openapi.yaml"), events = yaml("contrato/eventos.yaml").eventos;
const params = (r) => r.split("/").filter((x) => x.startsWith("{")).length;
const ops = operations(api).sort((a, b) => params(a.path) - params(b.path))   // /equipos/bambu before /equipos/{equipo}
  .map((o) => ({ ...o, re: new RegExp(`^${o.path.replace(/\{[^}]+\}/g, "[^/]+")}$`) }));
const sessions = new Map();

const server = createServer(async (req, res) => {
  const json = (c, d, h = {}) => { res.writeHead(c, { "content-type": "application/json; charset=utf-8", ...h }); res.end(d === undefined ? "" : JSON.stringify(d)); };
  const error = (c, codigo, mensaje) => json(c, { codigo, mensaje, idPeticion: randomUUID() });
  const path = new URL(req.url, "http://x").pathname.replace(/^\/api\/v1/, "");
  const op = ops.find((o) => o.method === req.method.toLowerCase() && o.re.test(path));
  let body = "";
  for await (const x of req) body += x;
  if (!op) return error(404, "no_existe", "No existe");
  const role = sessions.get(/tonatiuh=([^;]+)/.exec(req.headers.cookie || "")?.[1]);
  if (!op["x-roles"].includes("publico")) {
    if (!role) return error(401, "sin_sesion", "Entra primero");
    if (!op["x-roles"].includes(role)) return error(403, "sin_permiso", "Tu rol no puede");
    if (op["x-pin"] && !req.headers["x-pin"]) return error(401, "falta_pin", "Falta el PIN");
  }
  if (op.operationId === "entrar" || op.operationId === "entrarPared") {
    let c = {};
    try { c = JSON.parse(body); } catch { return error(400, "json", "JSON inválido"); }
    const r = op.operationId === "entrarPared" ? "pared" : c.usuario === "admin" ? "admin" : c.usuario === "lector" ? "lector" : null;
    if (!r) return error(401, "credenciales", "Usuario o contraseña incorrectos");
    const id = randomUUID();
    sessions.set(id, r);
    return json(200, { ...JSON.parse(read("contrato/ejemplos/entrar.json")), usuario: c.usuario || "pared", rol: r }, { "set-cookie": `__Host-tonatiuh=${id}; Path=/; HttpOnly; Secure; SameSite=Strict` });
  }
  if (op.operationId === "quienSoy") return json(200, { ...JSON.parse(read("contrato/ejemplos/quienSoy.json")), usuario: role, rol: role });
  if (op.operationId === "eventosVivos") {
    res.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-store" });
    const names = Object.keys(events);
    let n = 0;
    const t = setInterval(() => { const e = names[n++ % names.length]; res.write(`id: ${n}\nevent: ${e}\ndata: ${JSON.stringify(JSON.parse(read(`contrato/ejemplos/evento.${e}.json`)))}\n\n`); }, 1000);
    return res.on("close", () => clearInterval(t));
  }
  const [c, s] = goodResponse(op);
  if (s) return json(c, JSON.parse(read(`contrato/ejemplos/${op.operationId}.json`)));
  res.writeHead(c);
  res.end();
});
server.listen(Number(process.env.PORT || process.env.PUERTO || 4010), "127.0.0.1", () => console.log(`simulator at http://127.0.0.1:${server.address().port}/api/v1`));
