// Deja .br, .zst y .gz junto a cada archivo de texto del sitio (el equipo no comprime nada al servir). Uso: precomprimir.mjs <carpeta>
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, gzipSync, zstdCompressSync, constants as c } from "node:zlib";

const carpeta = process.argv[2];
if (!carpeta) { console.error("uso: precomprimir.mjs <carpeta>"); process.exit(2); }
let n = 0;
for (const e of readdirSync(carpeta, { recursive: true, withFileTypes: true })) {
  if (!e.isFile() || !/\.(html|js|mjs|css|json|svg|txt|xml|wasm|webmanifest|map)$/.test(e.name)) continue;
  const ruta = join(e.parentPath, e.name), b = readFileSync(ruta);
  if (b.length < 512) continue;
  const v = {
    br: brotliCompressSync(b, { params: { [c.BROTLI_PARAM_QUALITY]: 11, [c.BROTLI_PARAM_SIZE_HINT]: b.length } }),
    zst: zstdCompressSync(b, { params: { [c.ZSTD_c_compressionLevel]: 19 } }),
    gz: gzipSync(b, { level: 9 }),
  };
  for (const [x, d] of Object.entries(v)) if (d.length < b.length) writeFileSync(`${ruta}.${x}`, d);
  n++;
}
console.log(`${n} archivos precomprimidos`);
