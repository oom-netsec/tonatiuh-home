// Serves build/ the way the gateway will: compressed, with a strict CSP and forwarding /api to the simulator (or to API=); keeps Host, like the gateway. Testing only.
import { createReadStream, existsSync, statSync } from 'node:fs';
import { createServer, request } from 'node:http';
import { extname, join, normalize } from 'node:path';
import { fileURLToPath } from 'node:url';

export const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; font-src 'self'; connect-src 'self'; media-src 'self' blob:; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'";
const B = process.env.BUILD ? `${process.env.BUILD.replace(/\/$/, '')}/` : fileURLToPath(new URL('../build/', import.meta.url)); // BUILD=folder compares another build
const MIME = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2', '.json': 'application/json' };

export function serve(api = 'http://127.0.0.1:4010') {
  return createServer((asks, gives) => {
    const path = decodeURIComponent(new URL(asks.url, 'http://x').pathname);
    if (path.startsWith('/api/') || path === '/__sim') {
      const u = new URL(asks.url, api);
      const r = request(u, { method: asks.method, headers: asks.headers }, (x) => { gives.writeHead(x.statusCode, x.headers); x.on('aborted', () => gives.destroy()); x.pipe(gives); });
      r.on('error', () => { if (!gives.headersSent) gives.writeHead(502, { 'content-type': 'application/json' }); gives.end('{"code":"no_core","message":"El núcleo no contesta","requestId":"-"}'); });
      gives.on('close', () => r.destroy());
      return asks.pipe(r);
    }
    let f = join(B, normalize(path));
    if (!f.startsWith(B) || !existsSync(f) || statSync(f).isDirectory()) f = join(B, 'index.html');
    const h = { 'content-type': MIME[extname(f)] ?? 'application/octet-stream', 'content-security-policy': CSP, 'x-content-type-options': 'nosniff', 'referrer-policy': 'no-referrer', 'cache-control': f.includes('/immutable/') ? 'public, max-age=31536000, immutable' : 'not-cache' };
    const accepts = asks.headers['accept-encoding'] ?? '';
    for (const [e, x] of [['br', '.br'], ['gzip', '.gz']]) if (accepts.includes(e) && existsSync(f + x)) { h['content-encoding'] = e; f += x; break; }
    gives.writeHead(200, h);
    createReadStream(f).pipe(gives);
  });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) serve(process.env.API).listen(Number(process.env.PORT || 4173), '127.0.0.1', () => console.log('http://localhost:4173'));
