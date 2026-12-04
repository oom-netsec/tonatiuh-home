// CSP sin 'unsafe-inline': el arranque que SvelteKit escribe dentro de index.html sale a un archivo con su hash, y se recomprime.
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { brotliCompressSync, constants, gzipSync } from 'node:zlib';
import { fileURLToPath } from 'node:url';

const B = fileURLToPath(new URL('../build/', import.meta.url));
const guarda = (r, t) => {
  writeFileSync(B + r, t);
  writeFileSync(`${B + r}.gz`, gzipSync(t, { level: 9 }));
  writeFileSync(`${B + r}.br`, brotliCompressSync(t, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }));
};
let html = readFileSync(`${B}index.html`, 'utf8');
const m = /<script>([\s\S]*?)<\/script>/.exec(html);
if (!m) throw new Error('No encontré el arranque en línea: ¿cambió SvelteKit?');
const codigo = m[1].replace(/\n\t+/g, '\n').trim(), nombre = `_app/immutable/arranque.${createHash('sha256').update(codigo).digest('hex').slice(0, 10)}.js`;
guarda(nombre, codigo);
guarda('arranque.css', readFileSync(`${B}arranque.css`));
html = html.replace(m[0], `<script src="/${nombre}"></script>`);
if (/<script>(?!<)|<style|\sstyle=|\son\w+=/.test(html)) throw new Error('Quedó algo en línea en index.html');
guarda('index.html', html);
