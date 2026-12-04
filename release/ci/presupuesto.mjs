// JS inicial comprimido (gzip) de un sitio estático: lo que index.html pide más lo que eso importa de forma estática.
// Lo que entra con import() (el 3D) no cuenta. Uso: presupuesto.mjs <carpeta> <tope kB>
import { readFileSync, existsSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { join, posix } from "node:path";

const [carpeta, tope] = [process.argv[2], Number(process.argv[3])];
if (!carpeta || !(tope > 0)) { console.error("uso: presupuesto.mjs <carpeta> <tope kB>"); process.exit(2); }
const html = readFileSync(join(carpeta, "index.html"), "utf8");
const vistos = new Map();
const local = (de, a) => a.startsWith(".") ? posix.join(posix.dirname(de), a) : a.replace(/^\//, "");
function sumar(ruta, arranque = false) {
  if (vistos.has(ruta)) return;
  const archivo = join(carpeta, ruta);
  if (!existsSync(archivo)) throw new Error(`index.html pide ${ruta} y no existe`);
  const js = readFileSync(archivo);
  vistos.set(ruta, gzipSync(js, { level: 9 }).length);
  // import"./x.js" y from"./x.js"; import("./x.js") queda fuera
  for (const m of js.toString().matchAll(/(?:\bimport|\bfrom)\s*["']([^"']+\.m?js)["']/g)) sumar(local(ruta, m[1]));
  // el script de arranque pide siempre sus import(): sí cuentan
  if (arranque) for (const m of js.toString().matchAll(/\bimport\(\s*["'`]([^"'`]+\.m?js)["'`]/g)) sumar(local(ruta, m[1]));
}
for (const m of html.matchAll(/(src|href)=["']([^"']+\.m?js)["']|import\(\s*["']([^"']+\.m?js)["']\s*\)/g)) sumar(local("index.html", m[2] ?? m[3]), m[1] === "src");
if (!vistos.size) { console.error("index.html no pide ningún JS: no se pudo medir"); process.exit(1); }
const kB = [...vistos.values()].reduce((a, b) => a + b, 0) / 1000;
console.log(`JS inicial: ${kB.toFixed(1)} kB comprimido en ${vistos.size} archivos (tope ${tope})`);
process.exit(kB > tope ? 1 : 0);
