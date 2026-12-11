// CSP without 'unsafe-inline': the boot script SvelteKit writes inside index.html moves to a hashed file, and gets recompressed.
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { brotliCompressSync, constants, gzipSync } from 'node:zlib';
import { fileURLToPath } from 'node:url';

const B = fileURLToPath(new URL('../build/', import.meta.url));
const saves = (r, t) => {
  writeFileSync(B + r, t);
  writeFileSync(`${B + r}.gz`, gzipSync(t, { level: 9 }));
  writeFileSync(`${B + r}.br`, brotliCompressSync(t, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }));
};
let html = readFileSync(`${B}index.html`, 'utf8');
const m = /<script>([\s\S]*?)<\/script>/.exec(html);
if (!m) throw new Error('Inline boot script not found: did SvelteKit change?');
const code = m[1].replace(/\n\t+/g, '\n').trim(), name = `_app/immutable/boot.${createHash('sha256').update(code).digest('hex').slice(0, 10)}.js`;
saves(name, code);
saves('boot.css', readFileSync(`${B}boot.css`));
html = html.replace(m[0], `<script src="/${name}"></script>`);
if (/<script>(?!<)|<style|\sstyle=|\son\w+=/.test(html)) throw new Error('Something inline is still left in index.html');
saves('index.html', html);
