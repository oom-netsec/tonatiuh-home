// Pruebas del contrato: nada abierto por omisión y ejemplos solo con datos de documentación.
import assert from "node:assert/strict";
import { test } from "node:test";
import { spawn } from "node:child_process";
import { Validator } from "@seriousme/openapi-schema-validator";
import Ajv from "ajv/dist/2020.js";
import formatos from "ajv-formats";
import { RAIZ, ejemplos, esquema, leer, operaciones, respuesta, yaml } from "./cargar.mjs";

const api = yaml("contrato/openapi.yaml"), eventos = yaml("contrato/eventos.yaml"), acciones = yaml("contrato/acciones.yaml");
const ops = operaciones(api), porId = Object.fromEntries(ops.map((o) => [o.operationId, o]));
const ROLES = ["admin", "lector", "pared", "publico"];
const ajv = new Ajv({ strict: false, allErrors: true });
formatos(ajv);

test("es OpenAPI válido", async () => {
  const r = await new Validator().validate(structuredClone(api));
  assert.ok(r.valid, JSON.stringify(r.errors)?.slice(0, 800));
});

test("cada operación declara id único, roles, PIN y errores", () => {
  assert.equal(new Set(ops.map((o) => o.operationId)).size, ops.length);
  for (const o of ops) {
    const n = `${o.metodo} ${o.ruta}`;
    assert.match(o.operationId ?? "", /^[a-z][A-Za-z]+$/, n);
    assert.ok(Array.isArray(o["x-roles"]) && o["x-roles"].length && o["x-roles"].every((r) => ROLES.includes(r)), `${n}: x-roles`);
    assert.equal(typeof o["x-pin"], "boolean", `${n}: x-pin`);
    assert.ok(o.summary, `${n}: summary`);
    if (!o["x-roles"].includes("publico")) for (const c of ["401", "403"]) assert.ok(o.responses[c], `${n}: falta ${c}`);
    if (o["x-pin"]) assert.ok(o.responses["423"] && o.params.some((p) => p.$ref?.endsWith("/Pin")), `${n}: PIN sin cabecera o sin 423`);
    if (o["x-pin"]) assert.ok(o.responses["503"], `${n}: sin el ejecutor no hay PIN: falta 503`);
  }
});

test("solo admin cambia cosas", () => {
  const libres = ["entrar", "entrarPared", "reclamarPrimerArranque", "terminarPrimerArranque", "salir", "preferenciasPropias", "crearPanel", "guardarPanel", "borrarPanel", "ordenarPaneles"]; // lo suyo
  for (const o of ops.filter((o) => o.metodo !== "get" && !libres.includes(o.operationId))) assert.deepEqual(o["x-roles"], ["admin"], o.operationId);
  for (const o of ops.filter((o) => o["x-roles"].includes("publico"))) assert.ok(["entrar", "entrarPared", "viva", "primerArranque", "reclamarPrimerArranque", "terminarPrimerArranque"].includes(o.operationId), `${o.operationId} es público`);
});

test("el lector y la pared leen lo mismo, salvo lo que es solo de admin", () => {
  const soloAdmin = ["descargarRespaldo", "exportarBitacora", "listarUsuarios", "listarLlavesPared", "listarSesiones", "simularProgramada", "camarasDescubiertas", "exportar", "tiposConector", "bloquesConector"];
  const soloPared = ["panelPared"];
  const sinPared = ["plantillasPuerto", "simulacro", "planEstado", "auditoria", "lineaTiempo", "paneles", "programadas", "corridasProgramada", "reportes", "reporte", "tendencias", "bloqueosWifi", "cambioBloqueoWifi", "puedeBloquear", "etiquetas", "versiones", "conectores", "agente", "computadoras", "observados"]; // traen configuración, o son de la cuenta; observados: IP y MAC de toda la red
  for (const o of ops.filter((o) => o.metodo === "get" && !o["x-roles"].includes("publico"))) {
    assert.deepEqual([...o["x-roles"]].sort(), soloAdmin.includes(o.operationId) ? ["admin"] : soloPared.includes(o.operationId) ? ["pared"] : sinPared.includes(o.operationId) ? ["admin", "lector"] : ["admin", "lector", "pared"], o.operationId);
  }
});

test("PIN donde dice el diseño", () => {
  const con = ["ejecutarAccion", "descargarRespaldo", "borrarRespaldo", "crearUsuario", "editarUsuario", "borrarUsuario", "crearLlavePared", "revocarLlavePared", "aplicarPlan", "prenderPlan", "deshacerPlan", "regresarPlan", "darPorBueno", "programar", "cambiarBloqueoWifi", "crearAgente", "rotarAgente", "revocarAgente", "importar", "confirmarProgramada"];
  assert.deepEqual(ops.filter((o) => o["x-pin"]).map((o) => o.operationId).sort(), [...con].sort());
});

test("acciones: lista cerrada, sin puertos fijos ni EWC (los de cada casa van en protegidos.json)", () => {
  assert.ok(!/\b(?:gi|fa|te|gigabitethernet)\d+\/\d+|ewc/i.test(JSON.stringify(acciones)));
  assert.deepEqual(Object.keys(acciones.acciones).sort(), ["apagar", "bounce", "descripcion", "guardar", "poe_apagar", "poe_prender", "poe_reiniciar", "prender", "probar_cable", "vlan"]);
  for (const [n, a] of Object.entries(acciones.acciones)) assert.ok(a.verifica && a.deshace !== undefined && a.objetivo, n);
  assert.deepEqual(api.components.schemas.Accion.properties.accion.enum.slice().sort(), Object.keys(acciones.acciones).sort());
});

test("cada respuesta JSON y cada evento tienen ejemplo válido", () => {
  const hay = new Set(ejemplos());
  const ver = (archivo, s) => {
    assert.ok(hay.has(archivo), `falta ejemplos/${archivo}`);
    const v = ajv.compile(esquema(api, s));
    assert.ok(v(JSON.parse(leer(`contrato/ejemplos/${archivo}`))), `${archivo}: ${ajv.errorsText(v.errors)}`);
    hay.delete(archivo);
  };
  for (const o of ops) { const [, s] = respuesta(o); if (s) ver(`${o.operationId}.json`, s); }
  for (const [n, s] of Object.entries(eventos.eventos)) ver(`evento.${n}.json`, s.datos);
  assert.deepEqual([...hay], [], "ejemplos que nadie usa");
});

// ── textos por clave ──────────────────────────────────────────────────────
const es = yaml("contrato/textos/es.yaml"), en = yaml("contrato/textos/en.yaml"), valores = yaml("contrato/textos/valores.yaml");
const formas = (m) => (typeof m === "string" ? [m] : [m.one, m.other]);
const huecos = (m) => [...new Set(formas(m).flatMap((t) => [...t.matchAll(/\{([^{}]*)\}/g)].map((x) => x[1])))].sort();
const esTexto = (x) => typeof x === "string", esEntero = Number.isInteger;
const TIPOS = {
  cadena: esTexto, entero: esEntero, segundos: (x) => esEntero(x) && x >= 0,
  mac: (x) => /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(x), ip: (x) => /^\d{1,3}(\.\d{1,3}){3}$/.test(x), puerto: (x) => /^[A-Za-z0-9][A-Za-z0-9.\/:-]{0,31}$/.test(x),
  momento: (x) => esTexto(x) && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(x), accion: (x) => x in acciones.acciones, campo: (x) => /^[\w.-]+$/.test(x),
  cadenas: (x) => Array.isArray(x) && x.every(esTexto),
  puertos: (x) => Array.isArray(x) && x.every((p) => TIPOS.puerto(p.puerto) && (p.descripcion === null || esTexto(p.descripcion)) && Object.keys(p).length === 2),
  pares: (x) => Array.isArray(x) && x.every((p) => esTexto(p.pines) && esTexto(p.estado) && (p.distancia === null || esEntero(p.distancia)) && ["m", "cm", "km", null].includes(p.unidad) && ["largo", "falla", null].includes(p.distanciaEs) && (p.distanciaEs === null) === (p.distancia === null) && Object.keys(p).length === 5),
  texto: (x) => { verTexto(x); return true; },
};
function verTexto(t, donde = "") {
  const d = es[t.clave]?.datos;
  assert.ok(en[t.clave] !== undefined, `${donde}: ${t.clave} is not in en.yaml (the canonical catalog)`);
  assert.ok(d, `${donde}: ${t.clave} is not in es.yaml`);
  assert.deepEqual(Object.keys(t.datos).sort(), Object.keys(d).sort(), `${donde} ${t.clave}`);
  for (const [k, v] of Object.entries(t.datos)) assert.ok(TIPOS[d[k]](v), `${donde} ${t.clave}: ${k} no es ${d[k]}`);
}

test("textos en inglés: comillas inglesas, no «»", () => {
  const malos = Object.entries(en).filter(([, v]) => /[«»]/.test(JSON.stringify(v))).map(([k]) => k);
  assert.deepEqual(malos, []);
});

test("texts: en.yaml is the reference; es.yaml has the same keys, placeholders and forms, both ways", () => {
  const faltan = (a, b) => Object.keys(a).filter((k) => !(k in b)).sort();
  assert.deepEqual(faltan(en, es), [], "in en.yaml but not translated in es.yaml");
  assert.deepEqual(faltan(es, en), [], "in es.yaml but not in the canonical en.yaml");
  for (const [k, texto] of Object.entries(en)) {
    const { datos, texto: traduccion, ...mas } = es[k];
    assert.match(k, /^[a-z0-9_]+(\.[a-z0-9_]+)+$/);
    assert.deepEqual(mas, {}, k);
    for (const t of Object.values(datos)) assert.ok(t in TIPOS, `${k}: tipo ${t}`);
    assert.equal(typeof texto, typeof traduccion, `${k}: plural in only one language`);
    for (const m of [texto, traduccion]) {
      assert.ok(formas(m).every((t) => esTexto(t) && t.trim()), k);
      if (typeof m !== "string") { assert.deepEqual(Object.keys(m), ["one", "other"], k); assert.equal(datos.n, "entero", `${k}: un plural cuenta n`); }
      assert.ok(formas(m).every((t) => !/[{}]/.test(t.replace(/\{[a-z]\w*\}/g, ""))), `${k}: solo {dato}`);
      assert.deepEqual(huecos(m), Object.keys(datos).filter((d) => d !== "n" || typeof m === "string" || huecos(m).includes("n")).sort(), `${k}: datos del texto`);
    }
  }
});

test("textos: los de los ejemplos existen, cumplen sus tipos y son de un campo que está", () => {
  let n = 0;
  const ver = (x, f) => {
    if (Array.isArray(x)) return x.forEach((y) => ver(y, f));
    if (!x || typeof x !== "object") return;
    for (const [k, t] of Object.entries(x.textos ?? {})) {
      const [campo, i] = k.split(".");
      assert.ok(x[campo] != null && (i === undefined || !Array.isArray(x[campo]) || x[campo][i] !== undefined), `${f}: textos.${k}`);
      verTexto(t, f); n++;
    }
    for (const [k, y] of Object.entries(x)) if (k !== "textos") ver(y, f);
  };
  for (const f of ejemplos()) ver(JSON.parse(leer(`contrato/ejemplos/${f}`)), f);
  assert.ok(n >= 20, `solo ${n}`);
});

test("textos: quién los lleva, siempre opcionales; la bitácora y el historial no", () => {
  const S = api.components.schemas, con = Object.keys(S).filter((k) => JSON.stringify(S[k]).includes("schemas/Textos"));
  assert.deepEqual(con.sort(), ["AccionDisponible", "AccionEstado", "Ap", "Direccion", "Error", "Hallado", "Hallazgo", "Incidente", "Interfaz", "Grupo", "Auditoria", "BloqueoWifi", "BloqueosWifi", "PuedeBloquear", "Versiones", "Conector", "ResultadoPrueba", "CambioBloqueoWifi", "CambioLinea", "Cobertura", "CorridaProgramada", "Programada", "Reporte", "SinHistoria", "Tendencia", "HallazgoAuditoria", "Plan", "PlanEstado", "PlantillaPuerto", "RenglonPlan", "RenglonSimulacro", "Simulacro", "PorAprobar", "Presencia", "RespaldosEquipo", "Tarea", "CambioImportado", "AvisoImportacion", "FichaWifi", "ClienteTplink", "Fuente", "TipoConector", "CampoConector", "PruebaConector"].sort());
  for (const k of con) assert.ok(!S[k].required.includes("textos"), k);
  for (const k of ["Preferencias", "LlavePared"]) { assert.deepEqual(S[k].properties.idioma.enum, ["es", "en"]); assert.ok(!S[k].required.includes("idioma"), k); }
  for (const id of ["guias", "exportarPlano", "exportarPlanos"]) assert.equal(porId[id].params.find((p) => p.name === "idioma")?.required, false, id);
});

test("progreso: la misma forma en acción y tarea, y nada que la pared no deba ver", () => {
  const { AccionEstado: A, Tarea: T, Resumen: R } = api.components.schemas;
  for (const k of ["fase", "antes", "despues", "detalle", "inicio", "fin", "duraS", "paso", "quien", "textos"]) assert.deepEqual(T.properties[k], A.properties[k], k);
  for (const k of ["duraS", "paso", "quien"]) assert.ok(!A.required.includes(k) && !T.required.includes(k), k);
  for (const x of [A, T]) for (const k of ["pin", "valor", "desde", "origen", "ip"]) assert.ok(!(k in x.properties), k);
  for (const k of ["accion", "tareas"]) assert.ok(k in R.properties && !R.required.includes(k), k);
});

test("textos: el vocabulario de la bitácora cubre cada acción y cada PIN", () => {
  const v = valores["asiento.que"];
  for (const a of Object.keys(acciones.acciones)) assert.ok(v[`accion: ${a}`], a);
  for (const o of ops.filter((o) => o["x-pin"] && o.operationId !== "ejecutarAccion")) assert.ok(v[o.operationId], o.operationId);
  assert.ok(Object.values(v).every((x) => esTexto(x) && x.trim()));
});

test("los ejemplos solo traen datos de documentación", () => {
  for (const f of ejemplos()) {
    const t = leer(`contrato/ejemplos/${f}`).toLowerCase();
    for (const m of t.match(/[0-9a-f]{2}(:[0-9a-f]{2}){5}/g) || []) assert.ok(m.startsWith("00:00:5e:00:53:"), `${f}: ${m}`);
    for (const ip of t.match(/\b\d{1,3}(\.\d{1,3}){3}\b/g) || []) assert.match(ip, /^(192\.0\.2|198\.51\.100|203\.0\.113)\./, `${f}: ${ip}`);
    for (const s of t.match(/"ssid": ?"[^"]*"/g) || []) assert.match(s, /"(mired|redejemplo|otrared)[^"]*"$/, `${f}: ${s}`);
  }
});

test("el simulador contesta según el rol", async () => {
  const p = spawn("node", [RAIZ + "release/contrato/simulador.mjs"], { env: { ...process.env, PUERTO: "4099" } });
  try {
    await new Promise((ok, no) => { p.stdout.once("data", ok); p.once("exit", no); });
    const u = "http://127.0.0.1:4099/api/v1", pide = (r, o = {}) => fetch(u + r, o);
    assert.equal((await pide("/equipos")).status, 401);
    const entra = async (usuario) => (await pide("/sesion", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ usuario, contrasena: "x" }) })).headers.get("set-cookie").split(";")[0];
    const lector = { cookie: await entra("lector") }, admin = { cookie: await entra("admin") };
    assert.equal((await pide("/equipos", { headers: lector })).status, 200);
    const e = await pide("/equipos", { method: "POST", headers: lector });
    assert.deepEqual([e.status, (await e.json()).codigo], [403, "sin_permiso"]);
    assert.equal((await pide("/acciones", { method: "POST", headers: admin })).status, 401);   // falta el PIN
    assert.equal((await pide("/acciones", { method: "POST", headers: { ...admin, "x-pin": "000000" } })).status, 202);
    assert.equal((await pide("/no-existe", { headers: admin })).status, 404);
  } finally { p.kill(); }
});

// ── ola 2 ─────────────────────────────────────────────────────────────────
test("plantillas: lista cerrada, por SNMP solo lo de acciones.yaml, nunca guardar", () => {
  const p = yaml("contrato/plantillas.yaml"), S = api.components.schemas;
  const conSNMP = ["descripcion", "vlan", "poe_apagar", "poe_prender", "apagar", "prender"];
  assert.ok(conSNMP.every((a) => a in acciones.acciones));
  assert.deepEqual(S.NombreAccion.enum.slice().sort(), Object.keys(acciones.acciones).sort());
  for (const n of ["RenglonSimulacro", "RenglonPlan"]) assert.deepEqual(S[n].properties.hace.enum, ["tonatiuh", "a_mano"], n);
  assert.ok(Array.isArray(p.prohibidos));
  assert.deepEqual(Object.keys(p.plantillas).sort(), S.PlantillaPuerto.properties.id.enum.slice().sort());
  for (const [id, t] of Object.entries(p.plantillas)) {
    assert.ok(`plantilla.${id}.nombre` in es, id);
    assert.equal(new Set(t.renglones.map((r) => r.familia)).size, t.renglones.length, `${id}: una familia por renglón`);
    assert.equal(new Set(t.renglones.map((r) => r.id)).size, t.renglones.length, `${id}: un id por renglón`);
    const usadas = new Set(t.renglones.flatMap((r) => huecos(r.renglon)));
    assert.deepEqual([...usadas].sort(), [...t.variables].sort(), id);
    for (const v of t.variables) assert.ok(v in p.variables, v);
    for (const r of t.renglones) {
      assert.ok(`plantilla.renglon.${r.id}` in es, `${id}: ${r.id}`);
      assert.ok(!r.renglon.startsWith("power inline") || r.corta === true, `${id}: ${r.renglon} puede cortar la energía`);
      assert.ok(r.via === "copiar" || conSNMP.includes(r.via), `${id}: ${r.renglon}`);
      assert.ok(r.renglon.replace(/^no /, "").startsWith(r.familia), `${id}: ${r.renglon} no es de «${r.familia}»`);
      if (r.via === "copiar") assert.ok(r.quitar && typeof r.porComprobar === "boolean", `${id}: ${r.renglon} se copia y no dice cómo quitarlo`);
      assert.ok(!/[\r\n;|]/.test(r.renglon + (r.quitar ?? "")), r.renglon);
    }
    assert.ok(t.renglones.findIndex((r) => r.via === "prender") in { "-1": 1, [t.renglones.length - 1]: 1 }, `${id}: prender va al final`);
  }
  const patron = new RegExp(p.variables.descripcion.patron);
  assert.ok(patron.test("AP Sala") && !patron.test(" a") && !patron.test("a ") && !patron.test("a\nb") && !patron.test("ñ") && !patron.test(""));
});

test("plan: lo que no se sabe se dice, y nunca se manda guardar", () => {
  const S = api.components.schemas, P = S.PlanEstado.properties;
  assert.ok(S.RenglonSimulacro.properties.estado.enum.includes("no_se_sabe") && S.RenglonPlan.properties.resultado.enum.includes("no_se_sabe"));
  assert.deepEqual(P.puede.items.enum, P.noPuede.items.properties.que.enum);
  assert.deepEqual(porId.prenderPlan["x-roles"], ["admin"]);
  for (const f of ejemplos()) {
    const x = JSON.parse(leer(`contrato/ejemplos/${f}`));
    for (const c of [...(x.copiar ?? []), ...(x.inverso ?? [])]) assert.ok(!/^(write|wr|copy|do )\b/.test(c), `${f}: ${c}`);
  }
});

test("acciones: las que se pueden y las que no, cada una una vez", () => {
  for (const x of JSON.parse(leer("contrato/ejemplos/accionesDisponibles.json"))) {
    const todas = [...x.acciones, ...x.noAplica.map((n) => n.accion)];
    assert.deepEqual(todas.sort(), Object.keys(acciones.acciones).filter((a) => a !== "guardar").sort());
    for (const l of x.limitadas) assert.equal(x.acciones.includes(l.accion), l.estado === "sin_comprobar", l.accion);
  }
});

test("auditoría: cada regla tiene su texto", () => {
  const ids = [...new Set(Object.keys(es).map((k) => /^auditoria\.(s\d+)\./.exec(k)?.[1]).filter(Boolean))];
  assert.equal(ids.length, 24);
  for (const i of ids) assert.ok(es[`auditoria.${i}.titulo`] && es[`auditoria.${i}.porque`], i);
});

// ── olas 3, 4a y 5 ────────────────────────────────────────────────────────
test("paneles: cada quien los suyos, acotados; la pared, solo el que le pusieron", () => {
  const S = api.components.schemas;
  for (const id of ["paneles", "crearPanel", "guardarPanel", "borrarPanel", "ordenarPaneles"]) {
    assert.deepEqual(porId[id]["x-roles"], ["admin", "lector"], id);
    assert.ok(!porId[id]["x-pin"], id);
  }
  assert.deepEqual(porId.ponerPanelPared["x-roles"], ["admin"]);
  assert.equal(porId.panelPared.params.length, 0); // no hay con qué pedir otro
  assert.equal(S.PanelNuevo.properties.piezas.maxItems, 24);
  const sinTope = (x, r) => {
    if (!x || typeof x !== "object") return;
    if (x.type === "array") assert.ok(x.maxItems > 0, `${r}: lista sin tope`);
    if (x.type === "string" && !x.enum && x.format !== "uuid") assert.ok(x.maxLength > 0, `${r}: texto sin tope`);
    for (const [k, v] of Object.entries(x)) sinTope(v, `${r}/${k}`);
  };
  for (const n of ["Pieza", "Escena", "PanelNuevo", "PanelGuardado"]) sinTope(S[n], n);
  assert.deepEqual(S.Escena.properties.tema.enum.filter(Boolean), S.Preferencias.properties.tema.enum);
  assert.ok(S.PanelGuardado.required.includes("revision"));
});

test("programadas: solo acciones de puerto, con PIN; nada de planes ni de guardar", () => {
  const S = api.components.schemas, A = S.ProgramadaNueva.properties.accion.enum;
  assert.ok(A.every((a) => a in acciones.acciones) && !A.includes("guardar"));
  assert.ok(porId.programar["x-pin"] && !porId.cancelarProgramada["x-pin"]);
  for (const k of ["pin", "plan", "plantilla"]) assert.ok(!JSON.stringify(S.ProgramadaNueva).includes(`"${k}"`), k);
  assert.deepEqual(S.CorridaProgramada.properties.resultado.enum, ["en_curso", "hecha", "fallo", "no_se_hizo"]);
  const dia = new RegExp(S.Cuando.properties.fecha.pattern), hora = new RegExp(S.Cuando.properties.hora.pattern);
  assert.ok(dia.test("2026-12-31") && !dia.test("2026-13-01") && !dia.test("2026-1-1") && hora.test("23:59") && !hora.test("24:00") && !hora.test("7:00"));
});

test("reporte y tendencias: cada dato dice qué tanto se midió, y sin historia no se opina", () => {
  const S = api.components.schemas, R = S.Reporte.properties;
  for (const k of ["internet", "caidas", "consumo", "energia", "cambios", "salud"]) assert.ok(R[k].required.includes("cobertura"), k);
  for (const k of ["antes", "ahora", "muestras", "regla", "motivo"]) assert.ok(S.Tendencia.required.includes(k), k);
  assert.ok(!S.Tendencia.properties.veredicto.enum.includes("sin_historia") && S.SinHistoria.required.includes("faltan"));
});

test("maqueta: pide sesión", () => {
  assert.deepEqual([...porId.maqueta["x-roles"]].sort(), ["admin", "lector", "pared"]);
  assert.ok(porId.maqueta.responses["401"] && !porId.maqueta["x-pin"]);
});

// ── ola 4b ────────────────────────────────────────────────────────────────
test("bloqueos Wi-Fi: cuatro órdenes, sin guardar, sin texto de personas", () => {
  const b = yaml("contrato/bloqueos.yaml"), S = api.components.schemas, N = S.BloqueoWifiNuevo.properties;
  assert.deepEqual(Object.fromEntries(Object.entries(b.ordenes).map(([k, o]) => [k, `${o.modo}: ${o.orden}`])), {
    leer: "exec: show wireless exclusionlist",
    bloquear: "configure: wireless exclusionlist {mac} description {marca}",
    desbloquear: "configure: no wireless exclusionlist {mac}",
    sacar: "exec: wireless client mac-address {mac} deauthenticate",
  });
  assert.deepEqual(b.sesion, ["terminal length 0", "configure terminal", "end", "exit"]);
  assert.deepEqual(Object.keys(b.variables).sort(), ["mac", "marca"]);
  const mac = new RegExp(b.variables.mac), marca = new RegExp(b.variables.marca);
  for (const x of ["0000.5e00.5301\n", "0000.5e00.5301 x", "0000.5E00.5301", "00:00:5e:00:53:01", ""]) assert.ok(!mac.test(x), x);
  for (const x of ["Tonatiuh-0197a000 x", "Tonatiuh-0197a00", "tonatiuh-0197a000", "Tonatiuh-0197a000\n"]) assert.ok(!marca.test(x), x);
  for (const r of b.cuenta) assert.ok(!/\b(secret|password|privilege 15|level 1[0-5])\b/.test(r), r);
  assert.deepEqual(N.accion.enum, ["bloquear", "desbloquear"]);
  assert.deepEqual(S.BloqueoWifiNuevo.required.slice().sort(), ["accion", "mac", "nombre"]);
  assert.ok(S.BloqueosWifi.properties.bloqueados.nullable && S.BloqueosWifi.properties.intocables.nullable);
  assert.ok(b.porHora === 5 && porId.cambiarBloqueoWifi.responses["429"]);
  assert.ok(!ops.some((o) => /intocable/i.test(o.ruta)), "los intocables no se editan por la API");
});

// ── ficha y versiones ────────────────────────────────────────────────────
test("ficha: todo opcional y acotado; lo leído no se puede escribir", () => {
  const S = api.components.schemas, F = ["serie", "softwareSO", "softwareVersion", "compra", "garantia", "etiquetas", "documentos"];
  for (const n of ["EquipoNuevo", "Equipo"]) for (const k of F) { assert.ok(S[n].properties[k], `${n}.${k}`); assert.ok(!S[n].required.includes(k), `${n}.${k}`); }
  for (const k of F) assert.deepEqual(S.EquipoNuevo.properties[k], S.Equipo.properties[k], k);
  assert.ok(!("softwareLeido" in S.EquipoNuevo.properties) && S.Equipo.properties.softwareLeido.nullable && !S.Equipo.required.includes("softwareLeido"));
  const dia = new RegExp(S.Equipo.properties.compra.pattern);
  assert.ok(dia.test("") && dia.test("2026-12-31") && !dia.test("2026-13-01") && !dia.test("2026-1-1"));
  for (const k of ["quien", "autor"]) assert.ok(!(k in S.CambioVersion.properties), k);
  for (const k of S.CambioVersion.properties.campo.enum) assert.ok(`linea.version.${k}` in es, k);
});

// ── conectores ────────────────────────────────────────────────────────────
test("conectores: lista cerrada; cada fuente de uno solo, lo que escriben con su lista y lo que no saben en los dos idiomas", () => {
  const c = yaml("contrato/conectores.yaml"), C = api.components.schemas.Conector, P = C.properties, id = new RegExp(P.id.pattern);
  assert.deepEqual(Object.keys(c.escribe).sort(), P.escribe.items.enum.slice().sort());
  const deFuente = {};
  for (const [k, x] of Object.entries(c.conectores)) {
    assert.ok(id.test(k) && /^\d+\.\d+\.\d+$/.test(x.version), k);
    assert.deepEqual(Object.keys(x).filter((y) => !["descubre", "escribe"].includes(y)).sort(), ["configuracion", "fuentes", "noSabe", "reconoce", "secretos", "tope", "version"], k);
    const servicios = x.escribe?.length ? ["ejecutor", "recolector"] : ["recolector"];
    assert.deepEqual(Object.keys(x.configuracion).sort(), servicios, `${k}: configuración de leer, y de escribir solo si escribe`);
    assert.deepEqual(Object.keys(x.secretos).sort(), servicios, `${k}: secretos por servicio`);
    assert.ok(x.descubre === undefined || x.descubre.every((d) => P.descubre.items.enum.includes(d)), k);
    for (const e of x.escribe ?? []) assert.ok(e in c.escribe, `${k}: ${e}`);
    for (const r of x.reconoce) assert.ok(P.reconoce.items.properties.como.enum.includes(r.como) && r.marca && r.modelo, k);
    assert.ok(Number.isInteger(x.tope.lecturaKb) && x.tope.lecturaKb > 0 && Number.isInteger(x.tope.minimoS) && x.tope.minimoS > 0, k);
    for (const s of Object.values(x.secretos).flat()) assert.match(s, /^([A-Z][A-Z0-9_]+|ewc_[a-z0-9_]+(\.json)?)\??$/, k);
    for (const [c, t] of Object.entries(x.configuracion).flatMap(([, v]) => Object.entries(v))) assert.match(t, /^(ip|puerto|url|huella|direccion|ruta|texto|mac|campos|lista|mapa|si)\??$/, `${k}: ${c}`);
    for (const f of [...Object.keys(x.configuracion.recolector), ...x.secretos.recolector.map((s) => s.replace(/\?$/, ""))]) assert.match(f, new RegExp(P.falta.items.pattern), `${k}: ${f}`);
    assert.ok(x.noSabe.length > 0, `${k}: todo conector dice qué no sabe`);
    x.noSabe.forEach((t, i) => { const clave = `conector.nosabe.${k.replaceAll("-", "_")}.${i}`; assert.equal(es[clave]?.texto, t, clave); assert.ok(en[clave], clave); });
    for (const f of x.fuentes) (deFuente[f] ??= []).push(k);
  }
  for (const [f, de] of Object.entries(deFuente)) assert.ok(de.length === 1 || (f === "camaras" && de.join() === "tapo,dahua,onvif,rtsp,descubrimiento"), `${f}: ${de}`);
  assert.deepEqual(Object.keys(deFuente).sort(), ["agentes", "bambu", "camaras", "computadora", "consumo", "ewc", "host", "impresora", "internet", "observados", "sondas", "switch", "syslog", "tplink", "vecinos", "velocidad"]);
  assert.ok(Object.keys(es).filter((k) => k.startsWith("conector.nosabe.")).every((k) => { const [, , q, i] = k.split("."); return c.conectores[q.replaceAll("_", "-")]?.noSabe[i] !== undefined; }), "sin textos de sobra");
  assert.ok(!JSON.stringify(c).match(/\b\d{1,3}(\.\d{1,3}){3}\b/), "sin direcciones");
  assert.ok(!ops.some((o) => o.ruta.startsWith("/ajustes/conectores") && o.metodo !== "get"), "no se configura por la API");
});

// ── varios switches ───────────────────────────────────────────────────────
test("varios switches: con uno solo nada cambia; la clave es opcional donde ya había un switch", () => {
  const S = api.components.schemas, P = api.components.parameters.ClaveSwitch, clave = new RegExp(P.schema.pattern);
  assert.ok(!P.required && P.in === "query");
  const conSwitch = ops.filter((o) => (o.parameters ?? []).some((p) => p.$ref === "#/components/parameters/ClaveSwitch")).map((o) => o.operationId).sort();
  assert.deepEqual(conSwitch, ["accionesDisponibles", "aplicarPlan", "plantillasPuerto", "puerto", "simulacro", "simularProgramada", "switch"]);
  for (const id of conSwitch) assert.ok(porId[id].responses["404"], `${id}: 404 si la clave no existe`);
  for (const n of ["Accion", "ProgramadaNueva", "AccionEstado", "Programada", "PlanEstado", "EventoRed", "CambioLinea"]) {
    assert.equal(S[n].properties.switch.pattern, P.schema.pattern, n);
    assert.ok(!(S[n].required ?? []).includes("switch"), `${n}: falta = el principal`);
  }
  assert.ok(!eventos.eventos.trafico.datos.required.includes("switch") && eventos.eventos.trafico.datos.properties.switch);
  assert.deepEqual(S.CambioLinea.properties.equipo.enum, ["switch", "ewc", "otro"], "sin valores nuevos: otro switch es «otro» con su equipoId");
  for (const x of ["switch", "sotano", "sw-2"]) assert.ok(clave.test(x), x);
  for (const x of ["Sotano", "2sw", "", "a".repeat(25), "sw_2", "sw.2"]) assert.ok(!clave.test(x), x);
  const puerto = new RegExp(S.Puerto.properties.puerto.pattern);
  for (const x of ["Gi0/1", "Gi1/0/48", "Te1/1/1", "Po1", "1", "eth0", "port-3", "1:2"]) assert.ok(puerto.test(x), x);
  for (const x of ["", " Gi0/1", "Gi0/1 ", "Gi0/1\n", "/1", "a".repeat(33), "Gi0/1;"]) assert.ok(!puerto.test(x), x);
  assert.ok(porId.switches && porId.switches["x-roles"].includes("pared"));
});

// ── cámaras ONVIF y RTSP ──────────────────────────────────────────────────
test("cámaras genéricas: solo se lee, nada de PTZ, configuración ni credenciales; descubrir solo propone", () => {
  const c = yaml("contrato/camaras.yaml"), S = api.components.schemas;
  const todas = Object.values(c.onvif).flat();
  assert.ok(todas.every((o) => /^Get[A-Z]\w+$/.test(o)), "ONVIF: solo Get…");
  const nunca = c.nunca.operaciones.map((p) => new RegExp("^" + p.replace("*", ".*") + "$"));
  for (const o of todas) assert.ok(!nunca.some((r) => r.test(o)), o);
  for (const x of ["ptz", "imaging", "events"]) assert.ok(c.nunca.servicios.includes(x) && !(x in c.onvif), x);
  for (const x of ["SetUser", "SystemReboot", "Set*", "Create*", "CreatePullPointSubscription"]) assert.ok(c.nunca.operaciones.includes(x), x);
  assert.deepEqual(c.rtsp, ["OPTIONS", "DESCRIBE"]);
  assert.ok(c.descubrir.cadaS >= 60 && c.descubrir.a === "239.255.255.250:3702");
  assert.deepEqual(S.Flujo.properties.tipo.enum, ["tapo", "dahua", "onvif", "rtsp"]);
  for (const k of ["ruta", "puerto", "perfil"]) assert.ok(!S.Flujo.required.includes(k) && !S.Flujo.properties[k].nullable, `${k}: opcional y sin null, así Tapo y Dahua salen como hoy`);
  const ruta = new RegExp(S.Flujo.properties.ruta.pattern);
  assert.ok(ruta.test("/stream1") && ruta.test("/cam/realmonitor?channel=1&subtype=1") && !ruta.test("rtsp://u:p@x/") && !ruta.test("stream1") && !ruta.test("/a b") && !ruta.test("/a\nb"));
  assert.equal(S.PruebaCamara.properties.contrasena.format, "password");
  assert.ok(S.FuenteVersion.enum.includes("onvif") && S.Conector.properties.descubre.items.enum.includes("ws-discovery"));
  for (const id of ["descubrirCamaras", "probarCamara", "camarasDescubiertas"]) assert.deepEqual(porId[id]["x-roles"], ["admin"], id);
  assert.ok(porId.descubrirCamaras.responses["429"] && porId.probarCamara.responses["400"]);
  assert.ok(!ops.some((o) => /ptz|imaging|onvif\/(set|config)/i.test(o.ruta)), "ninguna ruta mueve o configura una cámara");
});

// ── agentes ───────────────────────────────────────────────────────────────
test("agentes: publican y nada más; credencial por equipo que se ve una vez; el formato plano se lee igual", () => {
  const a = yaml("contrato/agentes.yaml"), S = api.components.schemas;
  for (const x of ["suscribirse a un tema", "recibir órdenes o archivos", "ejecutar lo que mande Tonatiuh", "abrir un puerto", "publicar fuera de su tema"]) assert.ok(a.nunca.includes(x), x);
  assert.equal(a.conexion.protocolo, "mqtt");
  assert.ok(a.conexion.retener === false && a.conexion.qos === 0 && a.conexion.tema.includes("{usuario}"));
  assert.ok(a.topes.mensajeKb <= 16 && a.topes.minimoS >= 30 && a.topes.agentes <= 32);
  assert.deepEqual(Object.keys(a.heredado).sort(), ["cpu", "disco_c", "disco_e", "encendido_h", "ram", "sshd"], "el formato plano se lee igual");
  const ej = JSON.parse(a.ejemplo.mensaje);
  assert.ok(Object.keys(ej).every((k) => k in a.publica), "el ejemplo solo trae lo de la lista");
  assert.ok(Buffer.byteLength(a.ejemplo.mensaje) <= a.topes.mensajeKb * 1024);
  const usuario = new RegExp(a.usuario.split(" ")[0]);
  assert.ok(usuario.test("agente-0197a000000070008000000000000001") && !usuario.test("agente-0197a0000000") && !usuario.test("agente-0197A000000070008000000000000001") && !usuario.test("laptop-1"));
  assert.ok(!("contrasena" in S.Agente.properties), "lo que se lee nunca trae la contraseña");
  assert.equal(S.AgenteNuevo.properties.contrasena.format, "password");
  for (const id of ["crearAgente", "rotarAgente", "revocarAgente"]) assert.ok(porId[id]["x-pin"] && porId[id]["x-roles"].join() === "admin", id);
  assert.ok(S.FuenteVersion.enum.includes("agente"));
  for (const k of ["servicios", "so", "parches", "parchesRevisado"]) assert.ok(!S.Computadora.required.includes(k), k);
  assert.ok(!ops.some((o) => o.ruta.includes("agente") && /orden|ejecutar|comando/.test(o.ruta)), "ninguna ruta le manda nada a un agente");
});

// ── 0.2: agregar aparato y pared ─────────────────────────────────────────
test("agregar aparato: el catálogo sale de conectores.yaml, los secretos nunca vuelven y nada pide PIN", () => {
  const c = yaml("contrato/conectores.yaml"), S = api.components.schemas;
  const instalacion = ["go2rtc", "syslog.escucha"]; // los pone el instalador, como las rutas
  const tipos = S.CampoConector.properties.tipo.enum;
  for (const [id, x] of Object.entries(c.conectores)) {
    for (const [campo, tipo] of Object.entries(x.configuracion.recolector ?? {})) {
      const t = tipo.replace(/\?$/, "");
      if (t === "ruta" || instalacion.includes(campo)) continue;
      assert.ok(tipos.includes(t), `${id}.${campo}: ${t}`);
      const clave = "conector.campo." + campo.replaceAll(".", "_").toLowerCase();
      assert.ok(es[clave] && en[clave], `${id}: falta el texto ${clave}`);
    }
    for (const s of x.secretos.recolector ?? []) {
      const clave = "conector.secreto." + s.replace(/\?$/, "").toLowerCase();
      assert.ok(es[clave] && en[clave], `${id}: falta el texto ${clave}`);
    }
  }
  assert.ok(!tipos.includes("ruta"));
  // nombre es la clave técnica y nunca se traduce; lo que se enseña es etiqueta (en español) y, en otro idioma, textos.etiqueta
  const secreto = S.TipoConector.properties.secretos.items;
  for (const [x, que] of [[S.CampoConector, "campo"], [secreto, "secreto"]]) {
    assert.ok(x.required.includes("etiqueta") && x.properties.etiqueta.type === "string", `${que} sin etiqueta`);
  }
  for (const t of JSON.parse(leer("contrato/ejemplos/tiposConector.json"))) {
    for (const x of [...t.campos, ...t.secretos]) {
      const clave = x.textos?.etiqueta?.clave;
      assert.ok(!x.textos?.nombre, `${t.id}.${x.nombre}: el nombre no se traduce`);
      assert.ok(clave && es[clave] && en[clave], `${t.id}.${x.nombre}: su etiqueta en es y en`);
      assert.equal(x.etiqueta, es[clave].texto ?? es[clave], `${t.id}.${x.nombre}: la etiqueta es el texto en español`);
    }
  }
  assert.equal(S.BloqueConector.properties.secretos.additionalProperties.type, "boolean", "de un secreto solo se dice si está puesto");
  assert.equal(S.BloqueNuevo.properties.secretos.additionalProperties.format, "password");
  assert.ok(!Object.keys(S.PruebaConector.properties).some((k) => /contrasena|secreto|password/i.test(k)), "la prueba no trae secretos");
  for (const id of ["tiposConector", "bloquesConector", "ponerBloqueConector", "quitarBloqueConector", "probarConector"]) {
    assert.deepEqual(porId[id]["x-roles"], ["admin"], id);
    assert.equal(porId[id]["x-pin"], false, `${id}: no escribe en ningún aparato`);
  }
  assert.ok(porId.probarConector.responses["429"], "una prueba a la vez");
  assert.ok(!ops.some((o) => o.ruta.startsWith("/conectores") && /ejecutor|escrib/i.test(o.ruta)), "lo del ejecutor no se configura por aquí");
  assert.deepEqual(S.Rearme.properties.estado.enum, ["al_dia", "pendiente", "fallo"]);
});

test("pared: fondo de hasta 2 MB en PNG, JPEG o SVG, y los pisos en el formato de siempre", () => {
  const S = api.components.schemas, tipos = ["image/png", "image/jpeg", "image/svg+xml"];
  assert.equal(S.FondoPiso.properties.bytes.maximum, 2 * 1024 * 1024);
  assert.deepEqual(S.FondoPiso.properties.tipo.enum, tipos);
  assert.deepEqual(Object.keys(porId.ponerFondoPiso.requestBody.content), ["application/octet-stream"], "el tipo se reconoce por el contenido");
  assert.deepEqual(Object.keys(porId.fondoPiso.responses["200"].content), tipos);
  assert.equal(porId.importarPisos.requestBody.content["application/json"].schema.items.$ref, "#/components/schemas/Piso");
  assert.ok(!S.Piso.required.includes("fondo"), "un piso de antes, sin fondo, sigue valiendo");
  for (const id of ["ponerFondoPiso", "quitarFondoPiso", "importarPisos", "crearPiso", "editarPiso", "quitarPiso"]) assert.deepEqual(porId[id]["x-roles"], ["admin"], id);
  const cab = porId.fondoPiso.responses["200"].headers;
  assert.deepEqual(cab["Content-Security-Policy"].schema.enum, ["sandbox; default-src 'none'; style-src 'unsafe-inline'"], "un SVG abierto directo no ejecuta nada");
  assert.deepEqual(cab["X-Content-Type-Options"].schema.enum, ["nosniff"]);
  assert.deepEqual(S.PisoNuevo.required.sort(), ["anchoCm", "fondoCm", "titulo"], "un piso vacío: nombre y medidas; sin cuartos");
  assert.ok(!S.Piso.required.includes("anchoCm") && S.Piso.properties.anchoCm.nullable, "un piso de antes no trae medidas");
  assert.match(S.BloqueNuevo.properties.secretos.description, /no viene, se queda como está.*null lo quita.*texto lo reemplaza/s);
});

test("primer arranque: sin PIN no se termina (el panel quedaría sin dueño de las escrituras)", () => {
  const S = api.components.schemas.TerminarPrimerArranque;
  assert.deepEqual(["ficha", "admin", "pin"].filter((c) => !S.required.includes(c)), [], "ficha, admin y pin son obligatorios");
  assert.equal(S.properties.pin.format, "password");
  assert.equal(porId.terminarPrimerArranque.requestBody.required, true);
});

test("exportar: un piso lleva sus medidas y nunca su fondo", () => {
  const P = api.components.schemas.PisoExportado.properties;
  for (const m of ["anchoCm", "fondoCm"]) assert.ok(P[m] && P[m].nullable && !api.components.schemas.PisoExportado.required.includes(m), `${m}: opcional`);
  assert.ok(!P.fondo, "la imagen no viaja en el archivo");
});
