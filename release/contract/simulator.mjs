// A simulated API built from the contract's examples: the frontend moves on without a backend. It honours roles and the PIN.
// Users: «admin» or «viewer» with any password. PORT (PUERTO also works; 4010 if neither is given).
import { createServer } from "node:http";
import { randomUUID } from "node:crypto";
import { read, operations, goodResponse, yaml } from "./load.mjs";

const api = yaml("openapi.yaml"), events = yaml("events.yaml").events;
const params = (r) => r.split("/").filter((x) => x.startsWith("{")).length;
const ops = operations(api).sort((a, b) => params(a.path) - params(b.path))   // /devices/bambu before /devices/{device}
  .map((o) => ({ ...o, re: new RegExp(`^${o.path.replace(/\{[^}]+\}/g, "[^/]+")}$`) }));
const sessions = new Map();

const server = createServer(async (req, res) => {
  const json = (c, d, h = {}) => { res.writeHead(c, { "content-type": "application/json; charset=utf-8", ...h }); res.end(d === undefined ? "" : JSON.stringify(d)); };
  const error = (c, code, message) => json(c, { code, message, requestId: randomUUID() });
  const path = new URL(req.url, "http://x").pathname.replace(/^\/api\/v1/, "");
  const op = ops.find((o) => o.method === req.method.toLowerCase() && o.re.test(path));
  let body = "";
  for await (const x of req) body += x;
  if (!op) return error(404, "not_found", "Not found");
  const role = sessions.get(/tonatiuh=([^;]+)/.exec(req.headers.cookie || "")?.[1]);
  if (!op["x-roles"].includes("public")) {
    if (!role) return error(401, "no_session", "Sign in first");
    if (!op["x-roles"].includes(role)) return error(403, "no_permission", "Your role cannot");
    if (op["x-pin"] && !req.headers["x-pin"]) return error(401, "missing_pin", "The PIN is missing");
  }
  if (op.operationId === "login" || op.operationId === "wallLogin") {
    let c = {};
    try { c = JSON.parse(body); } catch { return error(400, "json", "Invalid JSON"); }
    const r = op.operationId === "wallLogin" ? "wall" : c.user === "admin" ? "admin" : c.user === "viewer" ? "viewer" : null;
    if (!r) return error(401, "credential", "Wrong username or password");
    const id = randomUUID();
    sessions.set(id, r);
    return json(200, { ...JSON.parse(read("examples/login.json")), user: c.user || "wall", role: r }, { "set-cookie": `__Host-tonatiuh=${id}; Path=/; HttpOnly; Secure; SameSite=Strict` });
  }
  if (op.operationId === "whoAmI") return json(200, { ...JSON.parse(read("examples/whoAmI.json")), user: role, role });
  if (op.operationId === "liveEvents") {
    res.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-store" });
    const names = Object.keys(events);
    let n = 0;
    const t = setInterval(() => { const e = names[n++ % names.length]; res.write(`id: ${n}\nevent: ${e}\ndata: ${JSON.stringify(JSON.parse(read(`examples/event.${e}.json`)))}\n\n`); }, 1000);
    return res.on("close", () => clearInterval(t));
  }
  const [c, s] = goodResponse(op);
  if (s) return json(c, JSON.parse(read(`examples/${op.operationId}.json`)));
  res.writeHead(c);
  res.end();
});
server.listen(Number(process.env.PORT || process.env.PUERTO || 4010), "127.0.0.1", () => console.log(`simulator at http://127.0.0.1:${server.address().port}/api/v1`));
