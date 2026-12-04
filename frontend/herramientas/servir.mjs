// Sirve build/ como lo hará la puerta: comprimido, con CSP estricta y reenviando /api al simulador (o a API=); conserva Host, como la puerta. Solo para probar.
import { createReadStream, existsSync, statSync } from 'node:fs';
import { createServer, request } from 'node:http';
import { extname, join, normalize } from 'node:path';
import { fileURLToPath } from 'node:url';

export const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; font-src 'self'; connect-src 'self'; media-src 'self' blob:; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'";
const B = process.env.BUILD ? `${process.env.BUILD.replace(/\/$/, '')}/` : fileURLToPath(new URL('../build/', import.meta.url)); // BUILD=carpeta compara otra compilación
const MIME = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2', '.json': 'application/json' };

export function servir(api = 'http://127.0.0.1:4010') {
  return createServer((pide, da) => {
    const ruta = decodeURIComponent(new URL(pide.url, 'http://x').pathname);
    if (ruta.startsWith('/api/') || ruta === '/__sim') {
      const u = new URL(pide.url, api);
      const r = request(u, { method: pide.method, headers: pide.headers }, (x) => { da.writeHead(x.statusCode, x.headers); x.on('aborted', () => da.destroy()); x.pipe(da); });
      r.on('error', () => { if (!da.headersSent) da.writeHead(502, { 'content-type': 'application/json' }); da.end('{"codigo":"sin_nucleo","mensaje":"El núcleo no contesta","idPeticion":"-"}'); });
      da.on('close', () => r.destroy());
      return pide.pipe(r);
    }
    let f = join(B, normalize(ruta));
    if (!f.startsWith(B) || !existsSync(f) || statSync(f).isDirectory()) f = join(B, 'index.html');
    const h = { 'content-type': MIME[extname(f)] ?? 'application/octet-stream', 'content-security-policy': CSP, 'x-content-type-options': 'nosniff', 'referrer-policy': 'no-referrer', 'cache-control': f.includes('/immutable/') ? 'public, max-age=31536000, immutable' : 'no-cache' };
    const acepta = pide.headers['accept-encoding'] ?? '';
    for (const [e, x] of [['br', '.br'], ['gzip', '.gz']]) if (acepta.includes(e) && existsSync(f + x)) { h['content-encoding'] = e; f += x; break; }
    da.writeHead(200, h);
    createReadStream(f).pipe(da);
  });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) servir(process.env.API).listen(Number(process.env.PUERTO || 4173), '127.0.0.1', () => console.log('http://localhost:4173'));
