import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync, mkdirSync, rmSync } from "node:fs";
import { randomBytes } from "node:crypto";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const script = fileURLToPath(new URL("../ci/budget.mjs", import.meta.url)); // .pathname leaves %20 in paths with spaces
const filler = (kB) => `/*${randomBytes(kB * 1000).toString("base64")}*/`; // almost incompressible
const run = (files, limit) => {
  const d = mkdtempSync(join(tmpdir(), "budget-")); mkdirSync(join(d, "a"));
  for (const [n, c] of Object.entries(files)) writeFileSync(join(d, n), c);
  const r = spawnSync(process.execPath, [script, d, String(limit)], { encoding: "utf8" }); rmSync(d, { recursive: true }); return r;
};
const html = '<link rel="modulepreload" href="/a/one.js"><script src="./entry.js"></script>';
const base = { "index.html": html, "entry.js": 'import("./a/one.js")', "a/one.js": 'import"./two.js";const x=()=>import("./three.js")', "a/two.js": filler(20), "a/three.js": filler(300) };
test("within the limit; what loads on demand does not count", () => assert.equal(run(base, 200).status, 0));
test("over the limit", () => assert.equal(run({ ...base, "a/two.js": filler(250) }, 200).status, 1));
test("what the entry script asks for with import() does count", () => assert.equal(run({ ...base, "index.html": '<script src="entry.js"></script>', "a/one.js": filler(250) }, 200).status, 1));
test("no JS, or a missing file, does not pass silently", () => {
  assert.notEqual(run({ "index.html": "<p>" }, 200).status, 0);
  assert.notEqual(run({ "index.html": html, "entry.js": "" }, 200).status, 0);
});
