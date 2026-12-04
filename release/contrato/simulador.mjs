// API simulada con los ejemplos del contrato: frontend avanza sin backend. Respeta roles y PIN.
// Usuarios: «admin» o «lector» con cualquier contraseña. PUERTO (4010 si no se da).
import { createServer } from "node:http";
import { randomUUID } from "node:crypto";
import { leer, operaciones, respuesta, yaml } from "./cargar.mjs";

const api = yaml("contrato/openapi.yaml"), eventos = yaml("contrato/eventos.yaml").eventos;
const fijas = (r) => r.split("/").filter((x) => x.startsWith("{")).length;
const ops = operaciones(api).sort((a, b) => fijas(a.ruta) - fijas(b.ruta))   // /equipos/bambu antes que /equipos/{equipo}
  .map((o) => ({ ...o, re: new RegExp(`^${o.ruta.replace(/\{[^}]+\}/g, "[^/]+")}$`) }));
const sesiones = new Map();

const servidor = createServer(async (pide, da) => {
  const json = (c, d, h = {}) => { da.writeHead(c, { "content-type": "application/json; charset=utf-8", ...h }); da.end(d === undefined ? "" : JSON.stringify(d)); };
  const error = (c, codigo, mensaje) => json(c, { codigo, mensaje, idPeticion: randomUUID() });
  const ruta = new URL(pide.url, "http://x").pathname.replace(/^\/api\/v1/, "");
  const op = ops.find((o) => o.metodo === pide.method.toLowerCase() && o.re.test(ruta));
  let cuerpo = "";
  for await (const x of pide) cuerpo += x;
  if (!op) return error(404, "no_existe", "No existe");
  const rol = sesiones.get(/tonatiuh=([^;]+)/.exec(pide.headers.cookie || "")?.[1]);
  if (!op["x-roles"].includes("publico")) {
    if (!rol) return error(401, "sin_sesion", "Entra primero");
    if (!op["x-roles"].includes(rol)) return error(403, "sin_permiso", "Tu rol no puede");
    if (op["x-pin"] && !pide.headers["x-pin"]) return error(401, "falta_pin", "Falta el PIN");
  }
  if (op.operationId === "entrar" || op.operationId === "entrarPared") {
    let c = {};
    try { c = JSON.parse(cuerpo); } catch { return error(400, "json", "JSON inválido"); }
    const r = op.operationId === "entrarPared" ? "pared" : c.usuario === "admin" ? "admin" : c.usuario === "lector" ? "lector" : null;
    if (!r) return error(401, "credenciales", "Usuario o contraseña incorrectos");
    const id = randomUUID();
    sesiones.set(id, r);
    return json(200, { ...JSON.parse(leer("contrato/ejemplos/entrar.json")), usuario: c.usuario || "pared", rol: r }, { "set-cookie": `__Host-tonatiuh=${id}; Path=/; HttpOnly; Secure; SameSite=Strict` });
  }
  if (op.operationId === "quienSoy") return json(200, { ...JSON.parse(leer("contrato/ejemplos/quienSoy.json")), usuario: rol, rol });
  if (op.operationId === "eventosVivos") {
    da.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-store" });
    const nombres = Object.keys(eventos);
    let n = 0;
    const t = setInterval(() => { const e = nombres[n++ % nombres.length]; da.write(`id: ${n}\nevent: ${e}\ndata: ${JSON.stringify(JSON.parse(leer(`contrato/ejemplos/evento.${e}.json`)))}\n\n`); }, 1000);
    return da.on("close", () => clearInterval(t));
  }
  const [c, s] = respuesta(op);
  if (s) return json(c, JSON.parse(leer(`contrato/ejemplos/${op.operationId}.json`)));
  da.writeHead(c);
  da.end();
});
servidor.listen(Number(process.env.PUERTO || 4010), "127.0.0.1", () => console.log(`simulador en http://127.0.0.1:${servidor.address().port}/api/v1`));
