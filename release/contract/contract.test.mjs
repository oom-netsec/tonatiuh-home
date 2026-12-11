// Contract tests: nothing open by default, and examples with documentation data only.
import assert from "node:assert/strict";
import { test } from "node:test";
import { spawn } from "node:child_process";
import { Validator } from "@seriousme/openapi-schema-validator";
import Ajv from "ajv/dist/2020.js";
import addFormats from "ajv-formats";
import { fileURLToPath } from "node:url";
import { examples, schema, read, operations, goodResponse, yaml } from "./load.mjs";

const api = yaml("openapi.yaml"), events = yaml("events.yaml"), actions = yaml("actions.yaml");
const ops = operations(api), byId = Object.fromEntries(ops.map((o) => [o.operationId, o]));
const ROLES = ["admin", "viewer", "wall", "public"];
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
    if (!o["x-roles"].includes("public")) for (const c of ["401", "403"]) assert.ok(o.responses[c], `${n}: missing ${c}`);
    if (o["x-pin"]) assert.ok(o.responses["423"] && o.params.some((p) => p.$ref?.endsWith("/Pin")), `${n}: PIN without its header or without 423`);
    if (o["x-pin"]) assert.ok(o.responses["503"], `${n}: without the executor there is no PIN: missing 503`);
  }
});

test("only admin changes things", () => {
  const free = ["login", "wallLogin", "claimFirstRun", "finishFirstRun", "logout", "ownPreferences", "createPanel", "savePanel", "deletePanel", "sortPanels"]; // the user's own
  for (const o of ops.filter((o) => o.method !== "get" && !free.includes(o.operationId))) assert.deepEqual(o["x-roles"], ["admin"], o.operationId);
  for (const o of ops.filter((o) => o["x-roles"].includes("public"))) assert.ok(["login", "wallLogin", "live", "firstRun", "claimFirstRun", "finishFirstRun"].includes(o.operationId), `${o.operationId} is public`);
});

test("the viewer and the wall read the same, except what is admin-only", () => {
  const adminOnly = ["downloadBackup", "exportAuditLog", "listUsers", "listWallKeys", "listSessions", "simulateScheduledChange", "discoveredCameras", "export", "connectorTypes", "connectorBlocks"];
  const wallOnly = ["wallPanel"];
  const notWall = ["portTemplates", "dryRun", "planState", "audit", "timeline", "panels", "scheduledChanges", "scheduledChangeRuns", "reports", "report", "trends", "wifiBlocks", "wifiBlockChange", "canBlock", "labels", "versions", "connectors", "agent", "computers", "observed"]; // they carry configuration, or belong to the account; observed: IP and MAC of the whole network
  for (const o of ops.filter((o) => o.method === "get" && !o["x-roles"].includes("public"))) {
    assert.deepEqual([...o["x-roles"]].sort(), adminOnly.includes(o.operationId) ? ["admin"] : wallOnly.includes(o.operationId) ? ["wall"] : notWall.includes(o.operationId) ? ["admin", "viewer"] : ["admin", "viewer", "wall"], o.operationId);
  }
});

test("PIN where the design says", () => {
  const withPin = ["runAction", "downloadBackup", "deleteBackup", "createUser", "editUser", "deleteUser", "createWallKey", "revokeWallKey", "applyPlan", "enablePlanPort", "undoPlan", "revertPlan", "acceptPlan", "scheduleChange", "changeWifiBlock", "createAgent", "rotateAgent", "revokeAgent", "import", "confirmScheduledChange"];
  assert.deepEqual(ops.filter((o) => o["x-pin"]).map((o) => o.operationId).sort(), [...withPin].sort());
});

test("actions: a closed list, no fixed ports and no EWC (each home's go in protected.json)", () => {
  assert.ok(!/\b(?:gi|fa|te|gigabitethernet)\d+\/\d+|ewc/i.test(JSON.stringify(actions)));
  assert.deepEqual(Object.keys(actions.actions).sort(), ["bounce", "cable_test", "description", "off", "on", "poe_off", "poe_on", "poe_restart", "save", "vlan"]);
  for (const [n, a] of Object.entries(actions.actions)) assert.ok(a.verifies && a.undoes !== undefined && a.target, n);
  assert.deepEqual(api.components.schemas.Action.properties.action.enum.slice().sort(), Object.keys(actions.actions).sort());
});

test("every JSON response and every event has a valid example", () => {
  const present = new Set(examples());
  const check = (file, s) => {
    assert.ok(present.has(file), `missing examples/${file}`);
    const v = ajv.compile(schema(api, s));
    assert.ok(v(JSON.parse(read(`examples/${file}`))), `${file}: ${ajv.errorsText(v.errors)}`);
    present.delete(file);
  };
  for (const o of ops) { const [, s] = goodResponse(o); if (s) check(`${o.operationId}.json`, s); }
  for (const [n, s] of Object.entries(events.events)) check(`event.${n}.json`, s.data);
  assert.deepEqual([...present], [], "examples nobody uses");
});

// ── texts by key ──────────────────────────────────────────────────────────
const es = yaml("texts/es.yaml"), en = yaml("texts/en.yaml"), values = yaml("texts/values.yaml");
const forms = (m) => (typeof m === "string" ? [m] : [m.one, m.other]);
const placeholders = (m) => [...new Set(forms(m).flatMap((t) => [...t.matchAll(/\{([^{}]*)\}/g)].map((x) => x[1])))].sort();
const isString = (x) => typeof x === "string", isInteger = Number.isInteger;
const TYPES = {
  string: isString, integer: isInteger, seconds: (x) => isInteger(x) && x >= 0,
  mac: (x) => /^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(x), ip: (x) => /^\d{1,3}(\.\d{1,3}){3}$/.test(x), port: (x) => /^[A-Za-z0-9][A-Za-z0-9.\/:-]{0,31}$/.test(x),
  moment: (x) => isString(x) && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(x), action: (x) => x in actions.actions, field: (x) => /^[\w.-]+$/.test(x),
  strings: (x) => Array.isArray(x) && x.every(isString),   // a list of strings (0.3 «cadenas»)
  ports: (x) => Array.isArray(x) && x.every((p) => TYPES.port(p.port) && (p.description === null || isString(p.description)) && Object.keys(p).length === 2),
  pairs: (x) => Array.isArray(x) && x.every((p) => isString(p.pins) && isString(p.state) && (p.distance === null || isInteger(p.distance)) && ["m", "cm", "km", null].includes(p.unit) && ["length", "failure", null].includes(p.isDistance) && (p.isDistance === null) === (p.distance === null) && Object.keys(p).length === 5),
  text: (x) => { checkText(x); return true; },
};
function checkText(t, where = "") {
  const d = es[t.key]?.data;
  assert.ok(en[t.key] !== undefined, `${where}: ${t.key} is not in en.yaml (the canonical catalog)`);
  assert.ok(d, `${where}: ${t.key} is not in es.yaml`);
  assert.deepEqual(Object.keys(t.data).sort(), Object.keys(d).sort(), `${where} ${t.key}`);
  for (const [k, v] of Object.entries(t.data)) assert.ok(TYPES[d[k]](v), `${where} ${t.key}: ${k} is not ${d[k]}`);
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
    const { data, text: translation, ...rest } = es[k];
    assert.match(k, /^[a-z0-9_]+(\.[a-z0-9_]+)+$/);
    assert.deepEqual(rest, {}, k);
    for (const t of Object.values(data)) assert.ok(t in TYPES, `${k}: type ${t}`);
    assert.equal(typeof text, typeof translation, `${k}: plural in only one language`);
    for (const m of [text, translation]) {
      assert.ok(forms(m).every((t) => isString(t) && t.trim()), k);
      if (typeof m !== "string") { assert.deepEqual(Object.keys(m), ["one", "other"], k); assert.equal(data.n, "integer", `${k}: a plural counts n`); }
      assert.ok(forms(m).every((t) => !/[{}]/.test(t.replace(/\{[a-z]\w*\}/g, ""))), `${k}: only {name}`);
      assert.deepEqual(placeholders(m), Object.keys(data).filter((d) => d !== "n" || typeof m === "string" || placeholders(m).includes("n")).sort(), `${k}: the text's data`);
    }
  }
});

test("texts: those in the examples exist, match their types and belong to a field that is there", () => {
  let n = 0;
  const check = (x, f) => {
    if (Array.isArray(x)) return x.forEach((y) => check(y, f));
    if (!x || typeof x !== "object") return;
    for (const [k, t] of Object.entries(x.texts ?? {})) {
      const [field, i] = k.split(".");
      assert.ok(x[field] != null && (i === undefined || !Array.isArray(x[field]) || x[field][i] !== undefined), `${f}: texts.${k}`);
      checkText(t, f); n++;
    }
    for (const [k, y] of Object.entries(x)) if (k !== "texts") check(y, f);
  };
  for (const f of examples()) check(JSON.parse(read(`examples/${f}`)), f);
  assert.ok(n >= 20, `only ${n}`);
});

test("texts: who carries them, always optional; not the audit log or the history", () => {
  const S = api.components.schemas, withTexts = Object.keys(S).filter((k) => JSON.stringify(S[k]).includes("schemas/Texts"));
  assert.deepEqual(withTexts.sort(), ["AvailableAction", "ActionState", "Ap", "Address", "Error", "SearchMatch", "Finding", "Incident", "Interface", "Group", "Audit", "WifiBlock", "WifiBlocks", "CanBlock", "Versions", "Connector", "TestResult", "WifiBlockChange", "TimelineChange", "Coverage", "ScheduledChangeRun", "ScheduledChange", "Report", "NoHistory", "Trend", "AuditFinding", "Plan", "PlanState", "PortTemplate", "PlanLine", "DryRunLine", "DryRun", "Pending", "Presence", "DeviceConfigBackups", "Task", "ImportedChange", "ImportWarning", "WifiClientDetail", "TplinkClient", "Source", "ConnectorType", "ConnectorField", "ConnectorTest", "SupportedDevice", "ConnectorItems", "Bambu", "ControllerReading"].sort());
  for (const k of withTexts) assert.ok(!S[k].required.includes("texts"), k);
  for (const k of ["Preferences", "WallKey"]) { assert.deepEqual(S[k].properties.language.enum, ["es", "en"]); assert.ok(!S[k].required.includes("language"), k); }
  for (const id of ["guides", "exportFloorPlan", "exportFloorPlans"]) assert.equal(byId[id].params.find((p) => p.name === "language")?.required, false, id);
});

test("progress: the same shape in action and task, and nothing the wall must not see", () => {
  const { ActionState: A, Task: T, Summary: R } = api.components.schemas;
  for (const k of ["phase", "before", "after", "detail", "start", "end", "durationS", "step", "who", "texts"]) assert.deepEqual(T.properties[k], A.properties[k], k);
  for (const k of ["durationS", "step", "who"]) assert.ok(!A.required.includes(k) && !T.required.includes(k), k);
  for (const x of [A, T]) for (const k of ["pin", "value", "since", "origin", "ip"]) assert.ok(!(k in x.properties), k);
  for (const k of ["action", "tasks"]) assert.ok(k in R.properties && !R.required.includes(k), k);
});

test("texts: the audit log's vocabulary covers every action and every PIN", () => {
  const v = values["auditEntry.what"];
  for (const a of Object.keys(actions.actions)) assert.ok(v[`action: ${a}`], a);
  for (const o of ops.filter((o) => o["x-pin"] && o.operationId !== "runAction")) assert.ok(v[o.operationId], o.operationId);
  assert.ok(Object.values(v).every((x) => isString(x) && x.trim()));
});

test("the examples carry documentation data only", () => {
  for (const f of examples()) {
    const t = read(`examples/${f}`).toLowerCase();
    for (const m of t.match(/[0-9a-f]{2}(:[0-9a-f]{2}){5}/g) || []) assert.ok(m.startsWith("00:00:5e:00:53:"), `${f}: ${m}`);
    for (const ip of t.match(/\b\d{1,3}(\.\d{1,3}){3}\b/g) || []) assert.match(ip, /^(192\.0\.2|198\.51\.100|203\.0\.113)\./, `${f}: ${ip}`);
    for (const s of t.match(/"ssid": ?"[^"]*"/g) || []) assert.match(s, /"(mired|redejemplo|otrared)[^"]*"$/, `${f}: ${s}`);
  }
});

test("the simulator answers by role", async () => {
  const p = spawn("node", [fileURLToPath(new URL("simulator.mjs", import.meta.url))], { env: { ...process.env, PORT: "4099" } });
  try {
    await new Promise((ok, no) => { p.stdout.once("data", ok); p.once("exit", no); });
    const u = "http://127.0.0.1:4099/api/v1", req = (r, o = {}) => fetch(u + r, o);
    assert.equal((await req("/devices")).status, 401);
    const login = async (user) => (await req("/session", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ user, password: "x" }) })).headers.get("set-cookie").split(";")[0];
    const viewer = { cookie: await login("viewer") }, admin = { cookie: await login("admin") };
    assert.equal((await req("/devices", { headers: viewer })).status, 200);
    const e = await req("/devices", { method: "POST", headers: viewer });
    assert.deepEqual([e.status, (await e.json()).code], [403, "no_permission"]);
    assert.equal((await req("/actions", { method: "POST", headers: admin })).status, 401);   // no PIN
    assert.equal((await req("/actions", { method: "POST", headers: { ...admin, "x-pin": "000000" } })).status, 202);
    assert.equal((await req("/does-not-exist", { headers: admin })).status, 404);
  } finally { p.kill(); }
});

// ── wave 2 ────────────────────────────────────────────────────────────────
test("templates: a closed list, over SNMP only what is in actions.yaml, never save", () => {
  const p = yaml("templates.yaml"), S = api.components.schemas;
  const withSNMP = ["description", "vlan", "poe_off", "poe_on", "off", "on"];
  assert.ok(withSNMP.every((a) => a in actions.actions));
  assert.deepEqual(S.ActionName.enum.slice().sort(), Object.keys(actions.actions).sort());
  for (const n of ["DryRunLine", "PlanLine"]) assert.deepEqual(S[n].properties.doneBy.enum, ["tonatiuh", "manual"], n);   // «doneBy» is 0.3's «hace»: who does it
  assert.ok(Array.isArray(p.forbidden));
  assert.deepEqual(Object.keys(p.templates).sort(), S.PortTemplate.properties.id.enum.slice().sort());
  for (const [id, t] of Object.entries(p.templates)) {
    assert.ok(`template.${id}.name` in es, id);
    assert.equal(new Set(t.lines.map((r) => r.family)).size, t.lines.length, `${id}: one family per line`);
    assert.equal(new Set(t.lines.map((r) => r.id)).size, t.lines.length, `${id}: one id per line`);
    const used = new Set(t.lines.flatMap((r) => placeholders(r.line)));
    assert.deepEqual([...used].sort(), [...t.variables].sort(), id);
    for (const v of t.variables) assert.ok(v in p.variables, v);
    for (const r of t.lines) {
      assert.ok(`template.line.${r.id}` in es, `${id}: ${r.id}`);
      assert.ok(!r.line.startsWith("power inline") || r.cuts === true, `${id}: ${r.line} can cut the power`);
      assert.ok(r.via === "copy" || withSNMP.includes(r.via), `${id}: ${r.line}`);
      assert.ok(r.line.replace(/^no /, "").startsWith(r.family), `${id}: ${r.line} is not of «${r.family}»`);
      if (r.via === "copy") assert.ok(r.remove && typeof r.unverified === "boolean", `${id}: ${r.line} is copied and does not say how to remove it`);
      assert.ok(!/[\r\n;|]/.test(r.line + (r.remove ?? "")), r.line);
    }
    assert.ok(t.lines.findIndex((r) => r.via === "on") in { "-1": 1, [t.lines.length - 1]: 1 }, `${id}: on goes last`);
  }
  const pattern = new RegExp(p.variables.description.pattern);
  assert.ok(pattern.test("AP Living") && !pattern.test(" a") && !pattern.test("a ") && !pattern.test("a\nb") && !pattern.test("ñ") && !pattern.test(""));
});

test("plan: what is not known is said, and save is never sent", () => {
  const S = api.components.schemas, P = S.PlanState.properties;
  assert.ok(S.DryRunLine.properties.state.enum.includes("unknown") && S.PlanLine.properties.result.enum.includes("unknown"));
  assert.deepEqual(P.can.items.enum, P.cannot.items.properties.what.enum);
  assert.deepEqual(byId.enablePlanPort["x-roles"], ["admin"]);
  for (const f of examples()) {
    const x = JSON.parse(read(`examples/${f}`));
    const own = (k) => (Array.isArray(x) ? [] : x[k] ?? []);   // an array's «reverse» is its method, not a field
    for (const c of [...own("copy"), ...own("reverse")]) assert.ok(!/^(write|wr|copy|do )\b/.test(c), `${f}: ${c}`);
  }
});

test("actions: those that can be done and those that cannot, each once", () => {
  for (const x of JSON.parse(read("examples/availableActions.json"))) {
    const all = [...x.actions, ...x.notApplicable.map((n) => n.action)];
    assert.deepEqual(all.sort(), Object.keys(actions.actions).filter((a) => a !== "save").sort());
    for (const l of x.limited) assert.equal(x.actions.includes(l.action), l.state === "unchecked", l.action);
  }
});

test("audit: every rule has its text", () => {
  const ids = [...new Set(Object.keys(es).map((k) => /^audit\.(s\d+)\./.exec(k)?.[1]).filter(Boolean))];
  assert.equal(ids.length, 24);
  for (const i of ids) assert.ok(es[`audit.${i}.title`] && es[`audit.${i}.why`], i);
});

// ── waves 3, 4a and 5 ─────────────────────────────────────────────────────
test("panels: each user their own, bounded; the wall, only the one it was given", () => {
  const S = api.components.schemas;
  for (const id of ["panels", "createPanel", "savePanel", "deletePanel", "sortPanels"]) {
    assert.deepEqual(byId[id]["x-roles"], ["admin", "viewer"], id);
    assert.ok(!byId[id]["x-pin"], id);
  }
  assert.deepEqual(byId.setWallPanel["x-roles"], ["admin"]);
  assert.equal(byId.wallPanel.params.length, 0); // nothing to ask for another one with
  assert.equal(S.NewPanel.properties.pieces.maxItems, 24);
  const unbounded = (x, r) => {
    if (!x || typeof x !== "object") return;
    if (x.type === "array") assert.ok(x.maxItems > 0, `${r}: list without a limit`);
    if (x.type === "string" && !x.enum && x.format !== "uuid") assert.ok(x.maxLength > 0, `${r}: text without a limit`);
    for (const [k, v] of Object.entries(x)) unbounded(v, `${r}/${k}`);
  };
  for (const n of ["Piece", "Scene", "NewPanel", "SavedPanel"]) unbounded(S[n], n);
  assert.deepEqual(S.Scene.properties.theme.enum.filter(Boolean), S.Preferences.properties.theme.enum);
  assert.ok(S.SavedPanel.required.includes("revision"));
});

test("scheduled changes: port actions only, with PIN; no plans and no save", () => {
  const S = api.components.schemas, A = S.NewScheduledChange.properties.action.enum;
  assert.ok(A.every((a) => a in actions.actions) && !A.includes("save"));
  assert.ok(byId.scheduleChange["x-pin"] && !byId.cancelScheduledChange["x-pin"]);
  for (const k of ["pin", "plan", "template"]) assert.ok(!JSON.stringify(S.NewScheduledChange).includes(`"${k}"`), k);
  assert.deepEqual(S.ScheduledChangeRun.properties.result.enum, ["in_progress", "done", "failed", "not_done"]);
  const day = new RegExp(S.When.properties.date.pattern), hour = new RegExp(S.When.properties.hour.pattern);
  assert.ok(day.test("2026-12-31") && !day.test("2026-13-01") && !day.test("2026-1-1") && hour.test("23:59") && !hour.test("24:00") && !hour.test("7:00"));
});

test("report and trends: every figure says how much was measured, and without history there is no verdict", () => {
  const S = api.components.schemas, R = S.Report.properties;
  for (const k of ["internet", "outages", "usage", "power", "changes", "health"]) assert.ok(R[k].required.includes("coverage"), k);
  for (const k of ["before", "now", "samples", "rule", "reason"]) assert.ok(S.Trend.required.includes(k), k);
  assert.ok(!S.Trend.properties.verdict.enum.includes("no_history") && S.NoHistory.required.includes("missing"));
});

test("layout: requires a session", () => {
  assert.deepEqual([...byId.layout["x-roles"]].sort(), ["admin", "viewer", "wall"]);
  assert.ok(byId.layout.responses["401"] && !byId.layout["x-pin"]);
});

// ── wave 4b ───────────────────────────────────────────────────────────────
test("Wi-Fi blocks: four commands, no save, no text from people", () => {
  const b = yaml("blocks.yaml"), S = api.components.schemas, N = S.NewWifiBlock.properties;
  assert.deepEqual(Object.fromEntries(Object.entries(b.orders).map(([k, o]) => [k, `${o.mode}: ${o.order}`])), {
    read: "exec: show wireless exclusionlist",
    block: "configure: wireless exclusionlist {mac} description {brand}",
    unblock: "configure: no wireless exclusionlist {mac}",
    eject: "exec: wireless client mac-address {mac} deauthenticate",
  });
  assert.deepEqual(b.session, ["terminal length 0", "configure terminal", "end", "exit"]);
  assert.deepEqual(Object.keys(b.variables).sort(), ["brand", "mac"]);
  const mac = new RegExp(b.variables.mac), mark = new RegExp(b.variables.brand);
  for (const x of ["0000.5e00.5301\n", "0000.5e00.5301 x", "0000.5E00.5301", "00:00:5e:00:53:01", ""]) assert.ok(!mac.test(x), x);
  for (const x of ["Tonatiuh-0197a000 x", "Tonatiuh-0197a00", "tonatiuh-0197a000", "Tonatiuh-0197a000\n"]) assert.ok(!mark.test(x), x);
  for (const r of b.account) assert.ok(!/\b(secret|password|privilege 15|level 1[0-5])\b/.test(r), r);
  assert.deepEqual(N.action.enum, ["block", "unblock"]);
  assert.deepEqual(S.NewWifiBlock.required.slice().sort(), ["action", "mac", "name"]);
  assert.ok(S.WifiBlocks.properties.blocked.nullable && S.WifiBlocks.properties.untouchables.nullable);
  assert.ok(b.perHour === 5 && byId.changeWifiBlock.responses["429"]);
  assert.ok(!ops.some((o) => /untouchable|intocable/i.test(o.path)), "untouchable ones are not edited through the API");
});

// ── device profile and versions ───────────────────────────────────────────
test("profile: all optional and bounded; what was read cannot be written", () => {
  const S = api.components.schemas, F = ["serial", "softwareOs", "softwareVersion", "purchase", "warranty", "labels", "documents"];
  for (const n of ["NewDevice", "Device"]) for (const k of F) { assert.ok(S[n].properties[k], `${n}.${k}`); assert.ok(!S[n].required.includes(k), `${n}.${k}`); }
  for (const k of F) assert.deepEqual(S.NewDevice.properties[k], S.Device.properties[k], k);
  assert.ok(!("softwareReading" in S.NewDevice.properties) && S.Device.properties.softwareReading.nullable && !S.Device.required.includes("softwareReading"));
  const day = new RegExp(S.Device.properties.purchase.pattern);
  assert.ok(day.test("") && day.test("2026-12-31") && !day.test("2026-13-01") && !day.test("2026-1-1"));
  for (const k of ["who", "author"]) assert.ok(!(k in S.VersionChange.properties), k);
  for (const k of S.VersionChange.properties.field.enum) assert.ok(`timeline.version.${k}` in es, k);
});

// ── connectors ────────────────────────────────────────────────────────────
test("connectors: a closed list; each source from one only, what they write with its list and what they do not know in both languages", () => {
  const c = yaml("connectors.yaml"), C = api.components.schemas.Connector, P = C.properties, id = new RegExp(P.id.pattern);
  assert.deepEqual(Object.keys(c.writes).sort(), P.writes.items.enum.slice().sort());
  const bySource = {};
  const textKey = (k) => (k === "speedtest" ? "speed" : k.replaceAll("-", "_"));   // the speedtest connector's texts are under «speed» (glossary)
  for (const [k, x] of Object.entries(c.connectors)) {
    assert.ok(id.test(k) && /^\d+\.\d+\.\d+$/.test(x.version), k);
    assert.deepEqual(Object.keys(x).filter((y) => !["discovers", "writes", "items"].includes(y)).sort(), ["configuration", "limit", "recognizes", "secrets", "sources", "unknowns", "version"], k);
    // items (optional): the shape of each element of a list field, its fields and its secrets per element ({KEY})
    for (const [f, it] of Object.entries(x.items ?? {})) {
      assert.match(x.configuration.collector[f] ?? "", /^list\??$/, `${k}: items for ${f}, which is not one of its list fields`);
      for (const e of it.fields) {
        assert.ok(e.name && ["key", "ip", "port", "choice"].includes(e.type), `${k} ${f}: ${JSON.stringify(e)}`);
        if (e.type === "choice") assert.ok(e.choices?.length && (e.default === undefined || e.choices.includes(e.default)), `${k} ${f}.${e.name}: its choices`);
      }
      for (const e of it.secrets ?? []) assert.match(e.name, /^[A-Z][A-Z0-9_]*\{KEY\}[A-Z0-9_]*$/, `${k} ${f}: secret ${e.name}`);
    }
    const services = x.writes?.length ? ["collector", "executor"] : ["collector"];
    assert.deepEqual(Object.keys(x.configuration).sort(), services, `${k}: configuration for reading, and for writing only if it writes`);
    assert.deepEqual(Object.keys(x.secrets).sort(), services, `${k}: secrets per service`);
    assert.ok(x.discovers === undefined || x.discovers.every((d) => P.discovers.items.enum.includes(d)), k);
    for (const e of x.writes ?? []) assert.ok(e in c.writes, `${k}: ${e}`);
    for (const r of x.recognizes) assert.ok(P.recognizes.items.properties.how.enum.includes(r.how) && r.brand && r.model, k);
    assert.ok(Number.isInteger(x.limit.readingKb) && x.limit.readingKb > 0 && Number.isInteger(x.limit.minIntervalS) && x.limit.minIntervalS > 0, k);
    for (const s of Object.values(x.secrets).flat()) assert.match(s, /^([A-Z][A-Z0-9_]+|ewc_[a-z0-9_]+(\.json)?)\??$/, k);
    for (const [c, t] of Object.entries(x.configuration).flatMap(([, v]) => Object.entries(v))) assert.match(t, /^(ip|port|url|fingerprint|address|path|text|mac|fields|list|map|yes)\??$/, `${k}: ${c}`);
    for (const f of [...Object.keys(x.configuration.collector), ...x.secrets.collector.map((s) => s.replace(/\?$/, ""))]) assert.match(f, new RegExp(P.missing.items.pattern), `${k}: ${f}`);
    assert.ok(x.unknowns.length > 0, `${k}: every connector says what it does not know`);
    // connectors.yaml is in English since 0.4: it matches en.yaml, and es.yaml has its translation
    x.unknowns.forEach((t, i) => { const key = `connector.unknowns.${textKey(k)}.${i}`; assert.equal(en[key], t, key); assert.ok(es[key]?.text, key); });
    for (const f of x.sources) (bySource[f] ??= []).push(k);
  }
  for (const [f, from] of Object.entries(bySource)) assert.ok(from.length === 1 || (f === "cameras" && from.join() === "tapo,dahua,onvif,rtsp,discovery"), `${f}: ${from}`);
  // the sources come from connectors.yaml itself (a new connector's source needs no edit here); what is checked is that each one is a
  // well-formed name and that every «source.<name>.…» text speaks of a source some connector fills
  for (const f of Object.keys(bySource)) assert.match(f, /^[a-z][a-z0-9-]*(<key>)?$/, `source ${f}`);   // «sw-<key>»: one source per device
  for (const k of new Set([...Object.keys(en), ...Object.keys(es)].filter((k) => k.startsWith("source.")))) assert.ok(k.split(".")[1] in bySource, `${k}: no connector fills that source`);
  assert.ok(Object.keys(es).filter((k) => k.startsWith("connector.unknowns.")).every((k) => { const [, , q, i] = k.split("."); return Object.keys(c.connectors).some((k) => textKey(k) === q && c.connectors[k].unknowns[i] !== undefined); }), "no texts left over");
  assert.ok(!JSON.stringify(c).match(/\b\d{1,3}(\.\d{1,3}){3}\b/), "no addresses");
  assert.ok(!ops.some((o) => o.path.startsWith("/settings/connectors") && o.method !== "get"), "not configured through the API");
});

// ── several switches ──────────────────────────────────────────────────────
test("several switches: with only one nothing changes; the key is optional where there already was a switch", () => {
  const S = api.components.schemas, P = api.components.parameters.SwitchKey, key = new RegExp(P.schema.pattern);
  assert.ok(!P.required && P.in === "query");
  const withSwitch = ops.filter((o) => (o.parameters ?? []).some((p) => p.$ref === "#/components/parameters/SwitchKey")).map((o) => o.operationId).sort();
  assert.deepEqual(withSwitch, ["applyPlan", "availableActions", "dryRun", "port", "portTemplates", "simulateScheduledChange", "switch"]);
  for (const id of withSwitch) assert.ok(byId[id].responses["404"], `${id}: 404 if the key does not exist`);
  for (const n of ["Action", "NewScheduledChange", "ActionState", "ScheduledChange", "PlanState", "NetworkEvent", "TimelineChange"]) {
    assert.equal(S[n].properties.switch.pattern, P.schema.pattern, n);
    assert.ok(!(S[n].required ?? []).includes("switch"), `${n}: missing = the main one`);
  }
  assert.ok(!events.events.traffic.data.required.includes("switch") && events.events.traffic.data.properties.switch);
  assert.deepEqual(S.TimelineChange.properties.device.enum, ["switch", "ewc", "other"], "no new values: another switch is «other» with its deviceId");
  for (const x of ["switch", "basement", "sw-2"]) assert.ok(key.test(x), x);
  for (const x of ["Basement", "2sw", "", "a".repeat(25), "sw_2", "sw.2"]) assert.ok(!key.test(x), x);
  const port = new RegExp(S.Port.properties.port.pattern);
  for (const x of ["Gi0/1", "Gi1/0/48", "Te1/1/1", "Po1", "1", "eth0", "port-3", "1:2"]) assert.ok(port.test(x), x);
  for (const x of ["", " Gi0/1", "Gi0/1 ", "Gi0/1\n", "/1", "a".repeat(33), "Gi0/1;"]) assert.ok(!port.test(x), x);
  assert.ok(byId.switches && byId.switches["x-roles"].includes("wall"));
});

// ── ONVIF and RTSP cameras ────────────────────────────────────────────────
test("generic cameras: read only, no PTZ, configuration or credentials; discovery only proposes", () => {
  const c = yaml("cameras.yaml"), S = api.components.schemas;
  const all = Object.values(c.onvif).flat();
  assert.ok(all.every((o) => /^Get[A-Z]\w+$/.test(o)), "ONVIF: Get… only");
  const never = c.never.operations.map((p) => new RegExp("^" + p.replace("*", ".*") + "$"));
  for (const o of all) assert.ok(!never.some((r) => r.test(o)), o);
  for (const x of ["ptz", "imaging", "events"]) assert.ok(c.never.services.includes(x) && !(x in c.onvif), x);
  for (const x of ["SetUser", "SystemReboot", "Set*", "Create*", "CreatePullPointSubscription"]) assert.ok(c.never.operations.includes(x), x);
  assert.deepEqual(c.rtsp, ["OPTIONS", "DESCRIBE"]);
  assert.ok(c.discover.intervalS >= 60 && c.discover.a === "239.255.255.250:3702");
  assert.deepEqual(S.Stream.properties.type.enum, ["tapo", "dahua", "onvif", "rtsp"]);
  for (const k of ["path", "port", "profile"]) assert.ok(!S.Stream.required.includes(k) && !S.Stream.properties[k].nullable, `${k}: optional and not null, so Tapo and Dahua come out as today`);
  const path = new RegExp(S.Stream.properties.path.pattern);
  assert.ok(path.test("/stream1") && path.test("/cam/realmonitor?channel=1&subtype=1") && !path.test("rtsp://u:p@x/") && !path.test("stream1") && !path.test("/a b") && !path.test("/a\nb"));
  assert.equal(S.CameraTest.properties.password.format, "password");
  assert.ok(S.VersionSource.enum.includes("onvif") && S.Connector.properties.discovers.items.enum.includes("ws-discovery"));
  for (const id of ["discoverCameras", "testCamera", "discoveredCameras"]) assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
  assert.ok(byId.discoverCameras.responses["429"] && byId.testCamera.responses["400"]);
  assert.ok(!ops.some((o) => /ptz|imaging|onvif\/(set|config)/i.test(o.path)), "no path moves or configures a camera");
});

// ── agents ────────────────────────────────────────────────────────────────
test("agents: they publish and nothing else; a credential per device that is shown once; the flat format reads the same", () => {
  const a = yaml("agents.yaml"), S = api.components.schemas;
  for (const x of ["subscribe to a topic", "receive orders or files", "run what Tonatiuh sends", "open a port", "publish outside its topic"]) assert.ok(a.never.includes(x), x);
  assert.equal(a.connection.protocol, "mqtt");
  assert.ok(a.connection.retain === false && a.connection.qos === 0 && a.connection.topic.includes("{user}"));
  assert.ok(a.limits.messageKb <= 16 && a.limits.minIntervalS >= 30 && a.limits.agents <= 32);
  assert.deepEqual(Object.keys(a.legacy).sort(), ["cpu", "disk_c", "disk_e", "ram", "sshd", "uptime_h"], "the flat format reads the same");
  const ex = JSON.parse(a.example.message);
  assert.ok(Object.keys(ex).every((k) => k in a.publishes), "the example only carries what is on the list");
  assert.ok(Buffer.byteLength(a.example.message) <= a.limits.messageKb * 1024);
  const user = new RegExp(a.user.split(" ")[0]);
  assert.ok(user.test("agente-0197a000000070008000000000000001") && !user.test("agente-0197a0000000") && !user.test("agente-0197A000000070008000000000000001") && !user.test("laptop-1"));
  assert.ok(!("password" in S.Agent.properties), "what is read never carries the password");
  assert.equal(S.NewAgent.properties.password.format, "password");
  for (const id of ["createAgent", "rotateAgent", "revokeAgent"]) assert.ok(byId[id]["x-pin"] && byId[id]["x-roles"].join() === "admin", id);
  assert.ok(S.VersionSource.enum.includes("agent"));
  for (const k of ["services", "os", "patches", "patchesCheckedAt"]) assert.ok(S.Computer.properties[k] && !S.Computer.required.includes(k), k);
  assert.ok(!ops.some((o) => o.path.includes("agent") && /order|run|exec|command/.test(o.path)), "no path sends anything to an agent");
});

// ── 0.2: add a device, and the wall ───────────────────────────────────────
test("add a device: the catalog comes from connectors.yaml, secrets never come back and nothing asks for the PIN", () => {
  const c = yaml("connectors.yaml"), S = api.components.schemas;
  const installation = ["go2rtc", "syslog.listen"]; // set by the installer, like the paths
  const types = S.ConnectorField.properties.type.enum;
  for (const [id, x] of Object.entries(c.connectors)) {
    for (const [field, type] of Object.entries(x.configuration.collector ?? {})) {
      const t = type.replace(/\?$/, "");
      if (t === "path" || installation.includes(field)) continue;
      assert.ok(types.includes(t), `${id}.${field}: ${t}`);
      // 0.4 names a camelCase field in snake case (cameraSources → camera_sources)
      const key = "connector.field." + field.replace(/([a-z0-9])([A-Z])/g, "$1_$2").replaceAll(".", "_").toLowerCase();
      assert.ok(es[key] && en[key], `${id}: missing the text ${key}`);
    }
    for (const s of x.secrets.collector ?? []) {
      const key = "connector.secret." + s.replace(/\?$/, "").toLowerCase();
      assert.ok(es[key] && en[key], `${id}: missing the text ${key}`);
    }
  }
  assert.ok(!types.includes("path"));
  // name is the technical key and is never translated; what is shown is label (in Spanish) and, in another language, texts.label
  const secret = S.ConnectorType.properties.secrets.items;
  for (const [x, what] of [[S.ConnectorField, "field"], [secret, "secret"]]) {
    assert.ok(x.required.includes("label") && x.properties.label.type === "string", `${what} without label`);
  }
  for (const t of JSON.parse(read("examples/connectorTypes.json"))) {
    for (const x of [...t.fields, ...t.secrets]) {
      const key = x.texts?.label?.key;
      assert.ok(!x.texts?.name, `${t.id}.${x.name}: the name is not translated`);
      assert.ok(key && es[key] && en[key], `${t.id}.${x.name}: its label in es and en`);
      assert.equal(x.label, en[key].text ?? en[key], `${t.id}.${x.name}: the label is the canonical English text (en.yaml)`);
    }
  }
  assert.equal(S.ConnectorBlock.properties.secrets.additionalProperties.type, "boolean", "of a secret, only whether it is set is said");
  assert.equal(S.NewConnectorBlock.properties.secrets.additionalProperties.format, "password");
  assert.ok(!Object.keys(S.ConnectorTest.properties).some((k) => /contrasena|secreto|password|secret/i.test(k)), "the test carries no secrets");
  for (const id of ["connectorTypes", "connectorBlocks", "setConnectorBlock", "removeConnectorBlock", "testConnector"]) {
    assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
    assert.equal(byId[id]["x-pin"], false, `${id}: writes to no device`);
  }
  assert.ok(byId.testConnector.responses["429"], "one test at a time");
  assert.ok(!ops.some((o) => o.path.startsWith("/connectors") && /executor|writ/i.test(o.path)), "the executor's settings are not configured here");
  assert.deepEqual(S.Reload.properties.state.enum, ["up_to_date", "pending", "failed"]);
});

test("wall: a background of up to 2 MB in PNG, JPEG or SVG, and floors in the usual format", () => {
  const S = api.components.schemas, types = ["image/png", "image/jpeg", "image/svg+xml"];
  assert.equal(S.FloorBackground.properties.bytes.maximum, 2 * 1024 * 1024);
  assert.deepEqual(S.FloorBackground.properties.type.enum, types);
  assert.deepEqual(Object.keys(byId.setFloorBackground.requestBody.content), ["application/octet-stream"], "the type is recognized by the content");
  assert.deepEqual(Object.keys(byId.floorBackground.responses["200"].content), types);
  assert.equal(byId.importFloors.requestBody.content["application/json"].schema.items.$ref, "#/components/schemas/Floor");
  assert.ok(!S.Floor.required.includes("background"), "an old floor, without a background, is still valid");
  for (const id of ["setFloorBackground", "removeFloorBackground", "importFloors", "createFloor", "editFloor", "removeFloor"]) assert.deepEqual(byId[id]["x-roles"], ["admin"], id);
  const headers = byId.floorBackground.responses["200"].headers;
  assert.deepEqual(headers["Content-Security-Policy"].schema.enum, ["sandbox; default-src 'none'; style-src 'unsafe-inline'"], "an SVG opened directly runs nothing");
  assert.deepEqual(headers["X-Content-Type-Options"].schema.enum, ["nosniff"]);
  assert.deepEqual(S.NewFloor.required.sort(), ["depthCm", "title", "widthCm"], "an empty floor: name and size; no rooms");
  assert.ok(!S.Floor.required.includes("widthCm") && S.Floor.properties.widthCm.nullable, "an old floor carries no size");
  assert.match(S.NewConnectorBlock.properties.secrets.description, /if absent, it stays as it is.*null removes it.*a string replaces it/s);
});

test("first run: it cannot finish without a PIN (the panel would be left with no owner for writes)", () => {
  const S = api.components.schemas.FinishFirstRun;
  assert.deepEqual(["token", "admin", "pin"].filter((c) => !S.required.includes(c)), [], "token, admin and pin are required");
  assert.equal(S.properties.pin.format, "password");
  assert.equal(byId.finishFirstRun.requestBody.required, true);
});

test("export: a floor carries its size and never its background", () => {
  const P = api.components.schemas.ExportedFloor.properties;
  for (const m of ["widthCm", "depthCm"]) assert.ok(P[m] && P[m].nullable && !api.components.schemas.ExportedFloor.required.includes(m), `${m}: optional`);
  assert.ok(!P.background, "the image does not travel in the file");
});
