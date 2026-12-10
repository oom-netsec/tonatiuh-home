// Contract tests: nothing open by default, and examples with documentation data only.
import assert from "node:assert/strict";
import { test } from "node:test";
import { spawn } from "node:child_process";
import { Validator } from "@seriousme/openapi-schema-validator";
import Ajv from "ajv/dist/2020.js";
import addFormats from "ajv-formats";
import { ROOT, examples, schema, read, operations, goodResponse, yaml } from "./load.mjs";

const api = yaml("contrato/openapi.yaml"), events = yaml("contrato/eventos.yaml"), actions = yaml("contrato/acciones.yaml");
const ops = operations(api), byId = Object.fromEntries(ops.map((o) => [o.operationId, o]));
const ROLES = ["admin", "lector", "pared", "publico"];
const ajv = new Ajv({ strict: false, allErrors: true });
addFormats(ajv);

test("is valid OpenAPI", async () => {
  const r = await new Validator().validate(structuredClone(api));
  assert.ok(r.valid, JSON.stringify(r.errors)?.slice(0, 800));
});

test("every operation declares a unique id, roles, PIN and errors", () => {
  assert.equal(new Set(ops.map((o) => o.operationId)).size, ops.length);
  for (const o of ops) {
    const n = `${o.method} ${o.path}`;
    assert.match(o.operationId ?? "", /^[a-z][A-Za-z]+$/, n);
    assert.ok(Array.isArray(o["x-roles"]) && o["x-roles"].length && o["x-roles"].every((r) => ROLES.includes(r)), `${n}: x-roles`);
    assert.equal(typeof o["x-pin"], "boolean", `${n}: x-pin`);
    assert.ok(o.summary, `${n}: summary`);
    if (!o["x-roles"].includes("publico")) for (const c of ["401", "403"]) assert.ok(o.responses[c], `${n}: missing ${c}`);
    if (o["x-pin"]) assert.ok(o.responses["423"] && o.params.some((p) => p.$ref?.endsWith("/Pin")), `${n}: PIN without its header or without 423`);
    if (o["x-pin"]) assert.ok(o.responses["503"], `${n}: without the executor there is no PIN: missing 503`);
  }
});

test("only admin changes things", () => {
  const free = ["entrar", "entrarPared", "reclamarPrimerArranque", "terminarPrimerArranque", "salir", "preferenciasPropias", "crearPanel", "guardarPanel", "borrarPanel", "ordenarPaneles"]; // the user's own
  for (const o of ops.filter((o) => o.method !== "get" && !free.includes(o.operationId))) assert.deepEqual(o["x-roles"], ["admin"], o.operationId);
  for (const o of ops.filter((o) => o["x-roles"].includes("publico"))) assert.ok(["entrar", "entrarPared", "viva", "primerArranque", "reclamarPrimerArranque", "terminarPrimerArranque"].includes(o.operationId), `${o.operationId} is public`);
});

test("the viewer and the wall read the same, except what is admin-only", () => {
  const adminOnly = ["descargarRespaldo", "exportarBitacora", "listarUsuarios", "listarLlavesPared", "listarSesiones", "simularProgramada", "camarasDescubiertas", "exportar", "tiposConector", "bloquesConector"];
  const wallOnly = ["panelPared"];
  const notWall = ["plantillasPuerto", "simulacro", "planEstado", "auditoria", "lineaTiempo", "paneles", "programadas", "corridasProgramada", "reportes", "reporte", "tendencias", "bloqueosWifi", "cambioBloqueoWifi", "puedeBloquear", "etiquetas", "versiones", "conectores", "agente", "computadoras", "observados"]; // they carry configuration, or belong to the account; observados: IP and MAC of the whole network
  for (const o of ops.filter((o) => o.method === "get" && !o["x-roles"].includes("publico"))) {
    assert.deepEqual([...o["x-roles"]].sort(), adminOnly.includes(o.operationId) ? ["admin"] : wallOnly.includes(o.operationId) ? ["pared"] : notWall.includes(o.operationId) ? ["admin", "lector"] : ["admin", "lector", "pared"], o.operationId);
  }
});

test("PIN where the design says", () => {
  const withPin = ["ejecutarAccion", "descargarRespaldo", "borrarRespaldo", "crearUsuario", "editarUsuario", "borrarUsuario", "crearLlavePared", "revocarLlavePared", "aplicarPlan", "prenderPlan", "deshacerPlan", "regresarPlan", "darPorBueno", "programar", "cambiarBloqueoWifi", "crearAgente", "rotarAgente", "revocarAgente", "importar", "confirmarProgramada"];
  assert.deepEqual(ops.filter((o) => o["x-pin"]).map((o) => o.operationId).sort(), [...withPin].sort());
});

test("actions: a closed list, no fixed ports and no EWC (each home's go in protegidos.json)", () => {
  assert.ok(!/\b(?:gi|fa|te|gigabitethernet)\d+\/\d+|ewc/i.test(JSON.stringify(actions)));
  assert.deepEqual(Object.keys(actions.acciones).sort(), ["apagar", "bounce", "descripcion", "guardar", "poe_apagar", "poe_prender", "poe_reiniciar", "prender", "probar_cable", "vlan"]);
  for (const [n, a] of Object.entries(actions.acciones)) assert.ok(a.verifica && a.deshace !== undefined && a.objetivo, n);
  assert.deepEqual(api.components.schemas.Accion.properties.accion.enum.slice().sort(), Object.keys(actions.acciones).sort());
});

test("every JSON response and every event has a valid example", () => {
  const present = new Set(examples());
  const check = (file, s) => {
    assert.ok(present.has(file), `missing ejemplos/${file}`);
    const v = ajv.compile(schema(api, s));
    assert.ok(v(JSON.parse(read(`contrato/ejemplos/${file}`))), `${file}: ${ajv.errorsText(v.errors)}`);
    present.delete(file);
  };
  for (const o of ops) { const [, s] = goodResponse(o); if (s) check(`${o.operationId}.json`, s); }
  for (const [n, s] of Object.entries(events.eventos)) check(`evento.${n}.json`, s.datos);
  assert.deepEqual([...present], [], "examples nobody uses");
});

// ── texts by key ──────────────────────────────────────────────────────────
const es = yaml("contrato/textos/es.yaml"), en = yaml("contrato/textos/en.yaml"), values = yaml("contrato/textos/valores.yaml");
const forms = (m) => (typeof m === "string" ? [m] : [m.one, m.other]);
const placeholders = (m) => [...new Set(forms(m).flatMap((t) => [...t.matchAll(/\{([^{}]*)\}/g)].map((x) => x[1])))].sort();
const isString = (x) => typeof x === "string", isInteger = Number.isInteger;
const TYPES = {
  cadena: isString, entero: isInteger, segundos: (x) => isInteger(x) && x >= 0,
  mac: (x) => /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(x), ip: (x) => /^\d{1,3}(\.\d{1,3}){3}$/.test(x), puerto: (x) => /^[A-Za-z0-9][A-Za-z0-9.\/:-]{0,31}$/.test(x),
  momento: (x) => isString(x) && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(x), accion: (x) => x in actions.acciones, campo: (x) => /^[\w.-]+$/.test(x),
  cadenas: (x) => Array.isArray(x) && x.every(isString),
  puertos: (x) => Array.isArray(x) && x.every((p) => TYPES.puerto(p.puerto) && (p.descripcion === null || isString(p.descripcion)) && Object.keys(p).length === 2),
  pares: (x) => Array.isArray(x) && x.every((p) => isString(p.pines) && isString(p.estado) && (p.distancia === null || isInteger(p.distancia)) && ["m", "cm", "km", null].includes(p.unidad) && ["largo", "falla", null].includes(p.distanciaEs) && (p.distanciaEs === null) === (p.distancia === null) && Object.keys(p).length === 5),
  texto: (x) => { checkText(x); return true; },
};
function checkText(t, where = "") {
  const d = es[t.clave]?.datos;
  assert.ok(en[t.clave] !== undefined, `${where}: ${t.clave} is not in en.yaml (the canonical catalog)`);
  assert.ok(d, `${where}: ${t.clave} is not in es.yaml`);
  assert.deepEqual(Object.keys(t.datos).sort(), Object.keys(d).sort(), `${where} ${t.clave}`);
  for (const [k, v] of Object.entries(t.datos)) assert.ok(TYPES[d[k]](v), `${where} ${t.clave}: ${k} is not ${d[k]}`);
}

test("texts in English: English quotes, not «»", () => {
  const bad = Object.entries(en).filter(([, v]) => /[«»]/.test(JSON.stringify(v))).map(([k]) => k);
  assert.deepEqual(bad, []);
});

test("texts: en.yaml is the reference; es.yaml has the same keys, placeholders and forms, both ways", () => {
  const missing = (a, b) => Object.keys(a).filter((k) => !(k in b)).sort();
  assert.deepEqual(missing(en, es), [], "in en.yaml but not translated in es.yaml");
  assert.deepEqual(missing(es, en), [], "in es.yaml but not in the canonical en.yaml");
  for (const [k, text] of Object.entries(en)) {
    const { datos, texto: translation, ...rest } = es[k];
    assert.match(k, /^[a-z0-9_]+(\.[a-z0-9_]+)+$/);
    assert.deepEqual(rest, {}, k);
    for (const t of Object.values(datos)) assert.ok(t in TYPES, `${k}: type ${t}`);
    assert.equal(typeof text, typeof translation, `${k}: plural in only one language`);
    for (const m of [text, translation]) {
      assert.ok(forms(m).every((t) => isString(t) && t.trim()), k);
      if (typeof m !== "string") { assert.deepEqual(Object.keys(m), ["one", "other"], k); assert.equal(datos.n, "entero", `${k}: a plural counts n`); }
      assert.ok(forms(m).every((t) => !/[{}]/.test(t.replace(/\{[a-z]\w*\}/g, ""))), `${k}: only {name}`);
      assert.deepEqual(placeholders(m), Object.keys(datos).filter((d) => d !== "n" || typeof m === "string" || placeholders(m).includes("n")).sort(), `${k}: the text's data`);
    }
  }
});

test("texts: those in the examples exist, match their types and belong to a field that is there", () => {
  let n = 0;
  const check = (x, f) => {
    if (Array.isArray(x)) return x.forEach((y) => check(y, f));
    if (!x || typeof x !== "object") return;
    for (const [k, t] of Object.entries(x.textos ?? {})) {
      const [field, i] = k.split(".");
      assert.ok(x[field] != null && (i === undefined || !Array.isArray(x[field]) || x[field][i] !== undefined), `${f}: textos.${k}`);
      checkText(t, f); n++;
    }
    for (const [k, y] of Object.entries(x)) if (k !== "textos") check(y, f);
  };
  for (const f of examples()) check(JSON.parse(read(`contrato/ejemplos/${f}`)), f);
  assert.ok(n >= 20, `only ${n}`);
});

test("texts: who carries them, always optional; not the audit log or the history", () => {
  const S = api.components.schemas, withTexts = Object.keys(S).filter((k) => JSON.stringify(S[k]).includes("schemas/Textos"));
  assert.deepEqual(withTexts.sort(), ["AccionDisponible", "AccionEstado", "Ap", "Direccion", "Error", "Hallado", "Hallazgo", "Incidente", "Interfaz", "Grupo", "Auditoria", "BloqueoWifi", "BloqueosWifi", "PuedeBloquear", "Versiones", "Conector", "ResultadoPrueba", "CambioBloqueoWifi", "CambioLinea", "Cobertura", "CorridaProgramada", "Programada", "Reporte", "SinHistoria", "Tendencia", "HallazgoAuditoria", "Plan", "PlanEstado", "PlantillaPuerto", "RenglonPlan", "RenglonSimulacro", "Simulacro", "PorAprobar", "Presencia", "RespaldosEquipo", "Tarea", "CambioImportado", "AvisoImportacion", "FichaWifi", "ClienteTplink", "Fuente", "TipoConector", "CampoConector", "PruebaConector"].sort());
  for (const k of withTexts) assert.ok(!S[k].required.includes("textos"), k);
  for (const k of ["Preferencias", "LlavePared"]) { assert.deepEqual(S[k].properties.idioma.enum, ["es", "en"]); assert.ok(!S[k].required.includes("idioma"), k); }
  for (const id of ["guias", "exportarPlano", "exportarPlanos"]) assert.equal(byId[id].params.find((p) => p.name === "idioma")?.required, false, id);
});

test("progress: the same shape in action and task, and nothing the wall must not see", () => {
  const { AccionEstado: A, Tarea: T, Resumen: R } = api.components.schemas;
  for (const k of ["fase", "antes", "despues", "detalle", "inicio", "fin", "duraS", "paso", "quien", "textos"]) assert.deepEqual(T.properties[k], A.properties[k], k);
  for (const k of ["duraS", "paso", "quien"]) assert.ok(!A.required.includes(k) && !T.required.includes(k), k);
  for (const x of [A, T]) for (const k of ["pin", "valor", "desde", "origen", "ip"]) assert.ok(!(k in x.properties), k);
  for (const k of ["accion", "tareas"]) assert.ok(k in R.properties && !R.required.includes(k), k);
});

test("texts: the audit log's vocabulary covers every action and every PIN", () => {
  const v = values["asiento.que"];
  for (const a of Object.keys(actions.acciones)) assert.ok(v[`accion: ${a}`], a);
  for (const o of ops.filter((o) => o["x-pin"] && o.operationId !== "ejecutarAccion")) assert.ok(v[o.operationId], o.operationId);
  assert.ok(Object.values(v).every((x) => isString(x) && x.trim()));
});

test("the examples carry documentation data only", () => {
  for (const f of examples()) {
    const t = read(`contrato/ejemplos/${f}`).toLowerCase();
    for (const m of t.match(/[0-9a-f]{2}(:[0-9a-f]{2}){5}/g) || []) assert.ok(m.startsWith("00:00:5e:00:53:"), `${f}: ${m}`);
    for (const ip of t.match(/\b\d{1,3}(\.\d{1,3}){3}\b/g) || []) assert.match(ip, /^(192\.0\.2|198\.51\.100|203\.0\.113)\./, `${f}: ${ip}`);
    for (const s of t.match(/"ssid": ?"[^"]*"/g) || []) assert.match(s, /"(mired|redejemplo|otrared)[^"]*"$/, `${f}: ${s}`);
  }
});

test("the simulator answers by role", async () => {
  const p = spawn("node", [ROOT + "release/contract/simulator.mjs"], { env: { ...process.env, PORT: "4099" } });
  try {
    await new Promise((ok, no) => { p.stdout.once("data", ok); p.once("exit", no); });
    const u = "http://127.0.0.1:4099/api/v1", req = (r, o = {}) => fetch(u + r, o);
    assert.equal((await req("/equipos")).status, 401);
    const login = async (usuario) => (await req("/sesion", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ usuario, contrasena: "x" }) })).headers.get("set-cookie").split(";")[0];
    const viewer = { cookie: await login("lector") }, admin = { cookie: await login("admin") };
    assert.equal((await req("/equipos", { headers: viewer })).status, 200);
    const e = await req("/equipos", { method: "POST", headers: viewer });
    assert.deepEqual([e.status, (await e.json()).codigo], [403, "sin_permiso"]);
    assert.equal((await req("/acciones", { method: "POST", headers: admin })).status, 401);   // no PIN
    assert.equal((await req("/acciones", { method: "POST", headers: { ...admin, "x-pin": "000000" } })).status, 202);
    assert.equal((await req("/no-existe", { headers: admin })).status, 404);
  } finally { p.kill(); }
});

// ── wave 2 ────────────────────────────────────────────────────────────────
test("templates: a closed list, over SNMP only what is in acciones.yaml, never save", () => {
  const p = yaml("contrato/plantillas.yaml"), S = api.components.schemas;
  const withSNMP = ["descripcion", "vlan", "poe_apagar", "poe_prender", "apagar", "prender"];
  assert.ok(withSNMP.every((a) => a in actions.acciones));
  assert.deepEqual(S.NombreAccion.enum.slice().sort(), Object.keys(actions.acciones).sort());
  for (const n of ["RenglonSimulacro", "RenglonPlan"]) assert.deepEqual(S[n].properties.hace.enum, ["tonatiuh", "a_mano"], n);
  assert.ok(Array.isArray(p.prohibidos));
  assert.deepEqual(Object.keys(p.plantillas).sort(), S.PlantillaPuerto.properties.id.enum.slice().sort());
  for (const [id, t] of Object.entries(p.plantillas)) {
    assert.ok(`plantilla.${id}.nombre` in es, id);
    assert.equal(new Set(t.renglones.map((r) => r.familia)).size, t.renglones.length, `${id}: one family per line`);
    assert.equal(new Set(t.renglones.map((r) => r.id)).size, t.renglones.length, `${id}: one id per line`);
    const used = new Set(t.renglones.flatMap((r) => placeholders(r.renglon)));
    assert.deepEqual([...used].sort(), [...t.variables].sort(), id);
    for (const v of t.variables) assert.ok(v in p.variables, v);
    for (const r of t.renglones) {
      assert.ok(`plantilla.renglon.${r.id}` in es, `${id}: ${r.id}`);
      assert.ok(!r.renglon.startsWith("power inline") || r.corta === true, `${id}: ${r.renglon} can cut the power`);
      assert.ok(r.via === "copiar" || withSNMP.includes(r.via), `${id}: ${r.renglon}`);
      assert.ok(r.renglon.replace(/^no /, "").startsWith(r.familia), `${id}: ${r.renglon} is not of «${r.familia}»`);
      if (r.via === "copiar") assert.ok(r.quitar && typeof r.porComprobar === "boolean", `${id}: ${r.renglon} is copied and does not say how to remove it`);
      assert.ok(!/[\r\n;|]/.test(r.renglon + (r.quitar ?? "")), r.renglon);
    }
    assert.ok(t.renglones.findIndex((r) => r.via === "prender") in { "-1": 1, [t.renglones.length - 1]: 1 }, `${id}: prender goes last`);
  }
  const pattern = new RegExp(p.variables.descripcion.patron);
  assert.ok(pattern.test("AP Sala") && !pattern.test(" a") && !pattern.test("a ") && !pattern.test("a\nb") && !pattern.test("ñ") && !pattern.test(""));
});

test("plan: what is not known is said, and save is never sent", () => {
  const S = api.components.schemas, P = S.PlanEstado.properties;
  assert.ok(S.RenglonSimulacro.properties.estado.enum.includes("no_se_sabe") && S.RenglonPlan.properties.resultado.enum.includes("no_se_sabe"));
  assert.deepEqual(P.puede.items.enum, P.noPuede.items.properties.que.enum);
  assert.deepEqual(byId.prenderPlan["x-roles"], ["admin"]);
  for (const f of examples()) {
    const x = JSON.parse(read(`contrato/ejemplos/${f}`));
    for (const c of [...(x.copiar ?? []), ...(x.inverso ?? [])]) assert.ok(!/^(write|wr|copy|do )\b/.test(c), `${f}: ${c}`);
  }
});

test("actions: those that can be done and those that cannot, each once", () => {
  for (const x of JSON.parse(read("contrato/ejemplos/accionesDisponibles.json"))) {
    const all = [...x.acciones, ...x.noAplica.map((n) => n.accion)];
    assert.deepEqual(all.sort(), Object.keys(actions.acciones).filter((a) => a !== "guardar").sort());
    for (const l of x.limitadas) assert.equal(x.acciones.includes(l.accion), l.estado === "sin_comprobar", l.accion);
  }
});

test("audit: every rule has its text", () => {
  const ids = [...new Set(Object.keys(es).map((k) => /^auditoria\.(s\d+)\./.exec(k)?.[1]).filter(Boolean))];
  assert.equal(ids.length, 24);
  for (const i of ids) assert.ok(es[`auditoria.${i}.titulo`] && es[`auditoria.${i}.porque`], i);
});

// ── waves 3, 4a and 5 ─────────────────────────────────────────────────────
test("panels: each user their own, bounded; the wall, only the one it was given", () => {
  const S = api.components.schemas;
  for (const id of ["paneles", "crearPanel", "guardarPanel", "borrarPanel", "ordenarPaneles"]) {
    assert.deepEqual(byId[id]["x-roles"], ["admin", "lector"], id);
    assert.ok(!byId[id]["x-pin"], id);
  }
  assert.deepEqual(byId.ponerPanelPared["x-roles"], ["admin"]);
  assert.equal(byId.panelPared.params.length, 0); // nothing to ask for another one with
  assert.equal(S.PanelNuevo.properties.piezas.maxItems, 24);
  const unbounded = (x, r) => {
    if (!x || typeof x !== "object") return;
    if (x.type === "array") assert.ok(x.maxItems > 0, `${r}: list without a limit`);
    if (x.type === "string" && !x.enum && x.format !== "uuid") assert.ok(x.maxLength > 0, `${r}: text without a limit`);
    for (const [k, v] of Object.entries(x)) unbounded(v, `${r}/${k}`);
  };
  for (const n of ["Pieza", "Escena", "PanelNuevo", "PanelGuardado"]) unbounded(S[n], n);
  assert.deepEqual(S.Escena.properties.tema.enum.filter(Boolean), S.Preferencias.properties.tema.enum);
  assert.ok(S.PanelGuardado.required.includes("revision"));
});

test("scheduled changes: port actions only, with PIN; no plans and no save", () => {
  const S = api.components.schemas, A = S.ProgramadaNueva.properties.accion.enum;
  assert.ok(A.every((a) => a in actions.acciones) && !A.includes("guardar"));
  assert.ok(byId.programar["x-pin"] && !byId.cancelarProgramada["x-pin"]);
  for (const k of ["pin", "plan", "plantilla"]) assert.ok(!JSON.stringify(S.ProgramadaNueva).includes(`"${k}"`), k);
  assert.deepEqual(S.CorridaProgramada.properties.resultado.enum, ["en_curso", "hecha", "fallo", "no_se_hizo"]);
  const day = new RegExp(S.Cuando.properties.fecha.pattern), hour = new RegExp(S.Cuando.properties.hora.pattern);
  assert.ok(day.test("2026-12-31") && !day.test("2026-13-01") && !day.test("2026-1-1") && hour.test("23:59") && !hour.test("24:00") && !hour.test("7:00"));
});

test("report and trends: every figure says how much was measured, and without history there is no verdict", () => {
  const S = api.components.schemas, R = S.Reporte.properties;
  for (const k of ["internet", "caidas", "consumo", "energia", "cambios", "salud"]) assert.ok(R[k].required.includes("cobertura"), k);
  for (const k of ["antes", "ahora", "muestras", "regla", "motivo"]) assert.ok(S.Tendencia.required.includes(k), k);
  assert.ok(!S.Tendencia.properties.veredicto.enum.includes("sin_historia") && S.SinHistoria.required.includes("faltan"));
});

test("layout: requires a session", () => {
  assert.deepEqual([...byId.maqueta["x-roles"]].sort(), ["admin", "lector", "pared"]);
  assert.ok(byId.maqueta.responses["401"] && !byId.maqueta["x-pin"]);
});

// ── wave 4b ───────────────────────────────────────────────────────────────
test("Wi-Fi blocks: four commands, no save, no text from people", () => {
  const b = yaml("contrato/bloqueos.yaml"), S = api.components.schemas, N = S.BloqueoWifiNuevo.properties;
  assert.deepEqual(Object.fromEntries(Object.entries(b.ordenes).map(([k, o]) => [k, `${o.modo}: ${o.orden}`])), {
    leer: "exec: show wireless exclusionlist",
    bloquear: "configure: wireless exclusionlist {mac} description {marca}",
    desbloquear: "configure: no wireless exclusionlist {mac}",
    sacar: "exec: wireless client mac-address {mac} deauthenticate",
  });
  assert.deepEqual(b.sesion, ["terminal length 0", "configure terminal", "end", "exit"]);
  assert.deepEqual(Object.keys(b.variables).sort(), ["mac", "marca"]);
  const mac = new RegExp(b.variables.mac), mark = new RegExp(b.variables.marca);
  for (const x of ["0000.5e00.5301\n", "0000.5e00.5301 x", "0000.5E00.5301", "00:00:5e:00:53:01", ""]) assert.ok(!mac.test(x), x);
  for (const x of ["Tonatiuh-0197a000 x", "Tonatiuh-0197a00", "tonatiuh-0197a000", "Tonatiuh-0197a000\n"]) assert.ok(!mark.test(x), x);
  for (const r of b.cuenta) assert.ok(!/\b(secret|password|privilege 15|level 1[0-5])\b/.test(r), r);
  assert.deepEqual(N.accion.enum, ["bloquear", "desbloquear"]);
  assert.deepEqual(S.BloqueoWifiNuevo.required.slice().sort(), ["accion", "mac", "nombre"]);
  assert.ok(S.BloqueosWifi.properties.bloqueados.nullable && S.BloqueosWifi.properties.intocables.nullable);
  assert.ok(b.porHora === 5 && byId.cambiarBloqueoWifi.responses["429"]);
  assert.ok(!ops.some((o) => /intocable/i.test(o.path)), "untouchable ones are not edited through the API");
});

// ── device profile and versions ───────────────────────────────────────────
test("profile: all optional and bounded; what was read cannot be written", () => {
  const S = api.components.schemas, F = ["serie", "softwareSO", "softwareVersion", "compra", "garantia", "etiquetas", "documentos"];
  for (const n of ["EquipoNuevo", "Equipo"]) for (const k of F) { assert.ok(S[n].properties[k], `${n}.${k}`); assert.ok(!S[n].required.includes(k), `${n}.${k}`); }
  for (const k of F) assert.deepEqual(S.EquipoNuevo.properties[k], S.Equipo.properties[k], k);
  assert.ok(!("softwareLeido" in S.EquipoNuevo.properties) && S.Equipo.properties.softwareLeido.nullable && !S.Equipo.required.includes("softwareLeido"));
  const day = new RegExp(S.Equipo.properties.compra.pattern);
  assert.ok(day.test("") && day.test("2026-12-31") && !day.test("2026-13-01") && !day.test("2026-1-1"));
  for (const k of ["quien", "autor"]) assert.ok(!(k in S.CambioVersion.properties), k);
  for (const k of S.CambioVersion.properties.campo.enum) assert.ok(`linea.version.${k}` in es, k);
});

// ── connectors ────────────────────────────────────────────────────────────
test("connectors: a closed list; each source from one only, what they write with its list and what they do not know in both languages", () => {
  const c = yaml("contrato/conectores.yaml"), C = api.components.schemas.Conector, P = C.properties, id = new RegExp(P.id.pattern);
  assert.deepEqual(Object.keys(c.escribe).sort(), P.escribe.items.enum.slice().sort());
  const bySource = {};
  for (const [k, x] of Object.entries(c.conectores)) {
    assert.ok(id.test(k) && /^\d+\.\d+\.\d+$/.test(x.version), k);
    assert.deepEqual(Object.keys(x).filter((y) => !["descubre", "escribe"].includes(y)).sort(), ["configuracion", "fuentes", "noSabe", "reconoce", "secretos", "tope", "version"], k);
    const services = x.escribe?.length ? ["ejecutor", "recolector"] : ["recolector"];
    assert.deepEqual(Object.keys(x.configuracion).sort(), services, `${k}: configuration for reading, and for writing only if it writes`);
    assert.deepEqual(Object.keys(x.secretos).sort(), services, `${k}: secrets per service`);
    assert.ok(x.descubre === undefined || x.descubre.every((d) => P.descubre.items.enum.includes(d)), k);
    for (const e of x.escribe ?? []) assert.ok(e in c.escribe, `${k}: ${e}`);
    for (const r of x.reconoce) assert.ok(P.reconoce.items.properties.como.enum.includes(r.como) && r.marca && r.modelo, k);
    assert.ok(Number.isInteger(x.tope.lecturaKb) && x.tope.lecturaKb > 0 && Number.isInteger(x.tope.minimoS) && x.tope.minimoS > 0, k);
    for (const s of Object.values(x.secretos).flat()) assert.match(s, /^([A-Z][A-Z0-9_]+|ewc_[a-z0-9_]+(\.json)?)\??$/, k);
    for (const [c, t] of Object.entries(x.configuracion).flatMap(([, v]) => Object.entries(v))) assert.match(t, /^(ip|puerto|url|huella|direccion|ruta|texto|mac|campos|lista|mapa|si)\??$/, `${k}: ${c}`);
    for (const f of [...Object.keys(x.configuracion.recolector), ...x.secretos.recolector.map((s) => s.replace(/\?$/, ""))]) assert.match(f, new RegExp(P.falta.items.pattern), `${k}: ${f}`);
    assert.ok(x.noSabe.length > 0, `${k}: every connector says what it does not know`);
    x.noSabe.forEach((t, i) => { const key = `conector.nosabe.${k.replaceAll("-", "_")}.${i}`; assert.equal(es[key]?.texto, t, key); assert.ok(en[key], key); });
    for (const f of x.fuentes) (bySource[f] ??= []).push(k);
  }
  for (const [f, from] of Object.entries(bySource)) assert.ok(from.length === 1 || (f === "camaras" && from.join() === "tapo,dahua,onvif,rtsp,descubrimiento"), `${f}: ${from}`);
  assert.deepEqual(Object.keys(bySource).sort(), ["agentes", "bambu", "camaras", "computadora", "consumo", "ewc", "host", "impresora", "internet", "observados", "sondas", "switch", "syslog", "tplink", "vecinos", "velocidad"]);
  assert.ok(Object.keys(es).filter((k) => k.startsWith("conector.nosabe.")).every((k) => { const [, , q, i] = k.split("."); return c.conectores[q.replaceAll("_", "-")]?.noSabe[i] !== undefined; }), "no texts left over");
  assert.ok(!JSON.stringify(c).match(/\b\d{1,3}(\.\d{1,3}){3}\b/), "no addresses");
  assert.ok(!ops.some((o) => o.path.startsWith("/ajustes/conectores") && o.method !== "get"), "not configured through the API");
});

// ── several switches ──────────────────────────────────────────────────────
test("several switches: with only one nothing changes; the key is optional where there already was a switch", () => {
  const S = api.components.schemas, P = api.components.parameters.ClaveSwitch, key = new RegExp(P.schema.pattern);
  assert.ok(!P.required && P.in === "query");
  const withSwitch = ops.filter((o) => (o.parameters ?? []).some((p) => p.$ref === "#/components/parameters/ClaveSwitch")).map((o) => o.operationId).sort();
  assert.deepEqual(withSwitch, ["accionesDisponibles", "aplicarPlan", "plantillasPuerto", "puerto", "simulacro", "simularProgramada", "switch"]);
  for (const id of withSwitch) assert.ok(byId[id].responses["404"], `${id}: 404 if the key does not exist`);
  for (const n of ["Accion", "ProgramadaNueva", "AccionEstado", "Programada", "PlanEstado", "EventoRed", "CambioLinea"]) {
    assert.equal(S[n].properties.switch.pattern, P.schema.pattern, n);
    assert.ok(!(S[n].required ?? []).includes("switch"), `${n}: missing = the main one`);
  }
  assert.ok(!events.eventos.trafico.datos.required.includes("switch") && events.eventos.trafico.datos.properties.switch);
  assert.deepEqual(S.CambioLinea.properties.equipo.enum, ["switch", "ewc", "otro"], "no new values: another switch is «otro» with its equipoId");
  for (const x of ["switch", "sotano", "sw-2"]) assert.ok(key.test(x), x);
  for (const x of ["Sotano", "2sw", "", "a".repeat(25), "sw_2", "sw.2"]) assert.ok(!key.test(x), x);
  const port = new RegExp(S.Puerto.properties.puerto.pattern);
  for (const x of ["Gi0/1", "Gi1/0/48", "Te1/1/1", "Po1", "1", "eth0", "port-3", "1:2"]) assert.ok(port.test(x), x);
  for (const x of ["", " Gi0/1", "Gi0/1 ", "Gi0/1\n", "/1", "a".repeat(33), "Gi0/1;"]) assert.ok(!port.test(x), x);
  assert.ok(byId.switches && byId.switches["x-roles"].includes("pared"));
});

// ── ONVIF and RTSP cameras ────────────────────────────────────────────────
test("generic cameras: read only, no PTZ, configuration or credentials; discovery only proposes", () => {
  const c = yaml("contrato/camaras.yaml"), S = api.components.schemas;
  const all = Object.values(c.onvif).flat();
  assert.ok(all.every((o) => /^Get[A-Z]\w+$/.test(o)), "ONVIF: Get… only");
  const never = c.nunca.operaciones.map((p) => new RegExp("^" + p.replace("*", ".*") + "$"));
  for (const o of all) assert.ok(!never.some((r) => r.test(o)), o);
  for (const x of ["ptz", "imaging", "events"]) assert.ok(c.nunca.servicios.includes(x) && !(x in c.onvif), x);
  for (const x of ["SetUser", "SystemReboot", "Set*", "Create*", "CreatePullPointSubscription"]) assert.ok(c.nunca.operaciones.includes(x), x);
  assert.deepEqual(c.rtsp, ["OPTIONS", "DESCRIBE"]);
  assert.ok(c.descubrir.cadaS >= 60 && c.descubrir.a === "239.255.255.250:3702");
  assert.deepEqual(S.Flujo.properties.tipo.enum, ["tapo", "dahua", "onvif", "rtsp"]);
  for (const k of ["ruta", "puerto", "perfil"]) assert.ok(!S.Flujo.required.includes(k) && !S.Flujo.properties[k].nullable, `${k}: optional and not null, so Tapo and Dahua come out as today`);
  const path = new RegExp(S.Flujo.properties.ruta.pattern);
  assert.ok(path.test("/stream1") && path.test("/cam/realmonitor?channel=1&subtype=1") && !path.test("rtsp://u:p@x/") && !path.test("stream1") && !path.test("/a b") && !path.test("/a\nb"));
  assert.equal(S.PruebaCamara.properties.contrasena.format, "password");
  assert.ok(S.FuenteVersion.enum.includes("onvif") && S.Conector.properties.descubre.items.enum.includes("ws-discovery"));
  for (const id of ["descubrirCamaras", "probarCamara", "camarasDescubiertas"]) assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
  assert.ok(byId.descubrirCamaras.responses["429"] && byId.probarCamara.responses["400"]);
  assert.ok(!ops.some((o) => /ptz|imaging|onvif\/(set|config)/i.test(o.path)), "no path moves or configures a camera");
});

// ── agents ────────────────────────────────────────────────────────────────
test("agents: they publish and nothing else; a credential per device that is shown once; the flat format reads the same", () => {
  const a = yaml("contrato/agentes.yaml"), S = api.components.schemas;
  for (const x of ["suscribirse a un tema", "recibir órdenes o archivos", "ejecutar lo que mande Tonatiuh", "abrir un puerto", "publicar fuera de su tema"]) assert.ok(a.nunca.includes(x), x);
  assert.equal(a.conexion.protocolo, "mqtt");
  assert.ok(a.conexion.retener === false && a.conexion.qos === 0 && a.conexion.tema.includes("{usuario}"));
  assert.ok(a.topes.mensajeKb <= 16 && a.topes.minimoS >= 30 && a.topes.agentes <= 32);
  assert.deepEqual(Object.keys(a.heredado).sort(), ["cpu", "disco_c", "disco_e", "encendido_h", "ram", "sshd"], "the flat format reads the same");
  const ex = JSON.parse(a.ejemplo.mensaje);
  assert.ok(Object.keys(ex).every((k) => k in a.publica), "the example only carries what is on the list");
  assert.ok(Buffer.byteLength(a.ejemplo.mensaje) <= a.topes.mensajeKb * 1024);
  const user = new RegExp(a.usuario.split(" ")[0]);
  assert.ok(user.test("agente-0197a000000070008000000000000001") && !user.test("agente-0197a0000000") && !user.test("agente-0197A000000070008000000000000001") && !user.test("laptop-1"));
  assert.ok(!("contrasena" in S.Agente.properties), "what is read never carries the password");
  assert.equal(S.AgenteNuevo.properties.contrasena.format, "password");
  for (const id of ["crearAgente", "rotarAgente", "revocarAgente"]) assert.ok(byId[id]["x-pin"] && byId[id]["x-roles"].join() === "admin", id);
  assert.ok(S.FuenteVersion.enum.includes("agente"));
  for (const k of ["servicios", "so", "parches", "parchesRevisado"]) assert.ok(!S.Computadora.required.includes(k), k);
  assert.ok(!ops.some((o) => o.path.includes("agente") && /orden|ejecutar|comando/.test(o.path)), "no path sends anything to an agent");
});

// ── 0.2: add a device, and the wall ───────────────────────────────────────
test("add a device: the catalog comes from conectores.yaml, secrets never come back and nothing asks for the PIN", () => {
  const c = yaml("contrato/conectores.yaml"), S = api.components.schemas;
  const installation = ["go2rtc", "syslog.escucha"]; // set by the installer, like the paths
  const types = S.CampoConector.properties.tipo.enum;
  for (const [id, x] of Object.entries(c.conectores)) {
    for (const [field, type] of Object.entries(x.configuracion.recolector ?? {})) {
      const t = type.replace(/\?$/, "");
      if (t === "ruta" || installation.includes(field)) continue;
      assert.ok(types.includes(t), `${id}.${field}: ${t}`);
      const key = "conector.campo." + field.replaceAll(".", "_").toLowerCase();
      assert.ok(es[key] && en[key], `${id}: missing the text ${key}`);
    }
    for (const s of x.secretos.recolector ?? []) {
      const key = "conector.secreto." + s.replace(/\?$/, "").toLowerCase();
      assert.ok(es[key] && en[key], `${id}: missing the text ${key}`);
    }
  }
  assert.ok(!types.includes("ruta"));
  // nombre is the technical key and is never translated; what is shown is etiqueta (in Spanish) and, in another language, textos.etiqueta
  const secret = S.TipoConector.properties.secretos.items;
  for (const [x, what] of [[S.CampoConector, "field"], [secret, "secret"]]) {
    assert.ok(x.required.includes("etiqueta") && x.properties.etiqueta.type === "string", `${what} without etiqueta`);
  }
  for (const t of JSON.parse(read("contrato/ejemplos/tiposConector.json"))) {
    for (const x of [...t.campos, ...t.secretos]) {
      const key = x.textos?.etiqueta?.clave;
      assert.ok(!x.textos?.nombre, `${t.id}.${x.nombre}: the name is not translated`);
      assert.ok(key && es[key] && en[key], `${t.id}.${x.nombre}: its label in es and en`);
      assert.equal(x.etiqueta, es[key].texto ?? es[key], `${t.id}.${x.nombre}: the label is the Spanish text`);
    }
  }
  assert.equal(S.BloqueConector.properties.secretos.additionalProperties.type, "boolean", "of a secret, only whether it is set is said");
  assert.equal(S.BloqueNuevo.properties.secretos.additionalProperties.format, "password");
  assert.ok(!Object.keys(S.PruebaConector.properties).some((k) => /contrasena|secreto|password/i.test(k)), "the test carries no secrets");
  for (const id of ["tiposConector", "bloquesConector", "ponerBloqueConector", "quitarBloqueConector", "probarConector"]) {
    assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
    assert.equal(byId[id]["x-pin"], false, `${id}: writes to no device`);
  }
  assert.ok(byId.probarConector.responses["429"], "one test at a time");
  assert.ok(!ops.some((o) => o.path.startsWith("/conectores") && /ejecutor|escrib/i.test(o.path)), "the executor's settings are not configured here");
  assert.deepEqual(S.Rearme.properties.estado.enum, ["al_dia", "pendiente", "fallo"]);
});

test("wall: a background of up to 2 MB in PNG, JPEG or SVG, and floors in the usual format", () => {
  const S = api.components.schemas, types = ["image/png", "image/jpeg", "image/svg+xml"];
  assert.equal(S.FondoPiso.properties.bytes.maximum, 2 * 1024 * 1024);
  assert.deepEqual(S.FondoPiso.properties.tipo.enum, types);
  assert.deepEqual(Object.keys(byId.ponerFondoPiso.requestBody.content), ["application/octet-stream"], "the type is recognized by the content");
  assert.deepEqual(Object.keys(byId.fondoPiso.responses["200"].content), types);
  assert.equal(byId.importarPisos.requestBody.content["application/json"].schema.items.$ref, "#/components/schemas/Piso");
  assert.ok(!S.Piso.required.includes("fondo"), "an old floor, without a background, is still valid");
  for (const id of ["ponerFondoPiso", "quitarFondoPiso", "importarPisos", "crearPiso", "editarPiso", "quitarPiso"]) assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
  const headers = byId.fondoPiso.responses["200"].headers;
  assert.deepEqual(headers["Content-Security-Policy"].schema.enum, ["sandbox; default-src 'none'; style-src 'unsafe-inline'"], "an SVG opened directly runs nothing");
  assert.deepEqual(headers["X-Content-Type-Options"].schema.enum, ["nosniff"]);
  assert.deepEqual(S.PisoNuevo.required.sort(), ["anchoCm", "fondoCm", "titulo"], "an empty floor: name and size; no rooms");
  assert.ok(!S.Piso.required.includes("anchoCm") && S.Piso.properties.anchoCm.nullable, "an old floor carries no size");
  assert.match(S.BloqueNuevo.properties.secretos.description, /no viene, se queda como está.*null lo quita.*texto lo reemplaza/s);
});

test("first run: it cannot finish without a PIN (the panel would be left with no owner for writes)", () => {
  const S = api.components.schemas.TerminarPrimerArranque;
  assert.deepEqual(["ficha", "admin", "pin"].filter((c) => !S.required.includes(c)), [], "ficha, admin and pin are required");
  assert.equal(S.properties.pin.format, "password");
  assert.equal(byId.terminarPrimerArranque.requestBody.required, true);
});

test("export: a floor carries its size and never its background", () => {
  const P = api.components.schemas.PisoExportado.properties;
  for (const m of ["anchoCm", "fondoCm"]) assert.ok(P[m] && P[m].nullable && !api.components.schemas.PisoExportado.required.includes(m), `${m}: optional`);
  assert.ok(!P.fondo, "the image does not travel in the file");
});
