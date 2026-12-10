// Leaves .br, .zst and .gz next to each text file of the site (the device compresses nothing while serving). Usage: precompress.mjs <folder>
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, gzipSync, zstdCompressSync, constants as c } from "node:zlib";

const folder = process.argv[2];
if (!folder) { console.error("usage: precompress.mjs <folder>"); process.exit(2); }
let n = 0;
for (const e of readdirSync(folder, { recursive: true, withFileTypes: true })) {
  if (!e.isFile() || !/\.(html|js|mjs|css|json|svg|txt|xml|wasm|webmanifest|map)$/.test(e.name)) continue;
  const path = join(e.parentPath, e.name), b = readFileSync(path);
  if (b.length < 512) continue;
  const v = {
    br: brotliCompressSync(b, { params: { [c.BROTLI_PARAM_QUALITY]: 11, [c.BROTLI_PARAM_SIZE_HINT]: b.length } }),
    zst: zstdCompressSync(b, { params: { [c.ZSTD_c_compressionLevel]: 19 } }),
    gz: gzipSync(b, { level: 9 }),
  };
  for (const [x, d] of Object.entries(v)) if (d.length < b.length) writeFileSync(`${path}.${x}`, d);
  n++;
}
console.log(`${n} files precompressed`);
