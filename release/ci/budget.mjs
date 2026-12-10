// Initial JS of a static site, compressed (gzip): what index.html asks for plus what that imports statically.
// What comes in with import() (the 3D) does not count. Usage: budget.mjs <folder> <limit kB>
import { readFileSync, existsSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { join, posix } from "node:path";

const [folder, limit] = [process.argv[2], Number(process.argv[3])];
if (!folder || !(limit > 0)) { console.error("usage: budget.mjs <folder> <limit kB>"); process.exit(2); }
const html = readFileSync(join(folder, "index.html"), "utf8");
const seen = new Map();
const local = (from, to) => to.startsWith(".") ? posix.join(posix.dirname(from), to) : to.replace(/^\//, "");
function add(path, entry = false) {
  if (seen.has(path)) return;
  const file = join(folder, path);
  if (!existsSync(file)) throw new Error(`index.html asks for ${path} and it does not exist`);
  const js = readFileSync(file);
  seen.set(path, gzipSync(js, { level: 9 }).length);
  // import"./x.js" and from"./x.js"; import("./x.js") stays out
  for (const m of js.toString().matchAll(/(?:\bimport|\bfrom)\s*["']([^"']+\.m?js)["']/g)) add(local(path, m[1]));
  // the entry script always asks for its import()s: those do count
  if (entry) for (const m of js.toString().matchAll(/\bimport\(\s*["'`]([^"'`]+\.m?js)["'`]/g)) add(local(path, m[1]));
}
for (const m of html.matchAll(/(src|href)=["']([^"']+\.m?js)["']|import\(\s*["']([^"']+\.m?js)["']\s*\)/g)) add(local("index.html", m[2] ?? m[3]), m[1] === "src");
if (!seen.size) { console.error("index.html asks for no JS: nothing could be measured"); process.exit(1); }
const kB = [...seen.values()].reduce((a, b) => a + b, 0) / 1000;
console.log(`initial JS: ${kB.toFixed(1)} kB compressed in ${seen.size} files (limit ${limit})`);
process.exit(kB > limit ? 1 : 0);
