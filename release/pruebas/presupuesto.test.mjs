import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync, mkdirSync, rmSync } from "node:fs";
import { randomBytes } from "node:crypto";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const guion = fileURLToPath(new URL("../ci/presupuesto.mjs", import.meta.url)); // .pathname deja %20 en rutas con espacios
const relleno = (kB) => `/*${randomBytes(kB * 1000).toString("base64")}*/`; // casi incompresible
const correr = (archivos, tope) => {
  const d = mkdtempSync(join(tmpdir(), "presupuesto-")); mkdirSync(join(d, "a"));
  for (const [n, c] of Object.entries(archivos)) writeFileSync(join(d, n), c);
  const r = spawnSync(process.execPath, [guion, d, String(tope)], { encoding: "utf8" }); rmSync(d, { recursive: true }); return r;
};
const html = '<link rel="modulepreload" href="/a/uno.js"><script src="./arranque.js"></script>';
const base = { "index.html": html, "arranque.js": 'import("./a/uno.js")', "a/uno.js": 'import"./dos.js";const x=()=>import("./tres.js")', "a/dos.js": relleno(20), "a/tres.js": relleno(300) };
test("dentro del tope; lo que entra bajo demanda no cuenta", () => assert.equal(correr(base, 200).status, 0));
test("pasa del tope", () => assert.equal(correr({ ...base, "a/dos.js": relleno(250) }, 200).status, 1));
test("lo que pide el arranque con import() sí cuenta", () => assert.equal(correr({ ...base, "index.html": '<script src="arranque.js"></script>', "a/uno.js": relleno(250) }, 200).status, 1));
test("sin JS o con un archivo que falta no pasa en silencio", () => {
  assert.notEqual(correr({ "index.html": "<p>" }, 200).status, 0);
  assert.notEqual(correr({ "index.html": html, "arranque.js": "" }, 200).status, 0);
});
