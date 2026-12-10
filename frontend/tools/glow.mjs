// Brillos prehechos (PNG con ruido para que el negro no haga bandas). Así el navegador no desenfoca ni filtra nada.
import { deflateSync } from 'node:zlib';

const crc = (() => {
  const t = Array.from({ length: 256 }, (_, n) => { for (let k = 0; k < 8; k++) n = n & 1 ? 0xedb88320 ^ (n >>> 1) : n >>> 1; return n >>> 0; });
  return (b) => { let c = 0xffffffff; for (const x of b) c = t[(c ^ x) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };
})();
let seed = 7; // ruido repetible: la misma compilación da el mismo archivo
const random = () => ((seed = (seed * 1664525 + 1013904223) >>> 0) / 2 ** 32);

function chunk(type, data) {
  const t = Buffer.concat([Buffer.from(type), data]), l = Buffer.alloc(4), c = Buffer.alloc(4);
  l.writeUInt32BE(data.length); c.writeUInt32BE(crc(t));
  return Buffer.concat([l, t, c]);
}

/** alfa(x,y) en 0..1 con x,y en -1..1; color fijo */
export function png(width, height, [r, g, b], alfa) {
  const f = Buffer.alloc((width * 4 + 1) * height);
  for (let y = 0; y < height; y++) for (let x = 0; x < width; x++) {
    const or = y * (width * 4 + 1) + 1 + x * 4;
    const a = alfa((x / (width - 1)) * 2 - 1, (y / (height - 1)) * 2 - 1) * 255;
    f[or] = r; f[or + 1] = g; f[or + 2] = b;
    f[or + 3] = Math.max(0, Math.min(255, Math.floor(a + random())));
  }
  const h = Buffer.alloc(13);
  h.writeUInt32BE(width, 0); h.writeUInt32BE(height, 4); h.set([8, 6, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', h), chunk('IDAT', deflateSync(f, { level: 9 })), chunk('IEND', Buffer.alloc(0))]);
}

const soft = (t) => { const u = Math.max(0, 1 - t); return u * u * (3 - 2 * u); };
export const halo = (c) => png(320, 320, c, (x, y) => 0.3 * soft(Math.hypot(x, y)) ** 1.6);
export const spark = (c) => png(48, 48, c, (x, y) => { const t = Math.hypot(x, y); return Math.min(1, 0.55 * soft(t) ** 2 + (t < 0.2 ? 1 : 0) * 1 + soft(t * 3.2) * 0.8); });
export const grain = () => png(128, 128, [255, 255, 255], () => 0.022 * random());
